package graph

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	perrors "github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/task"
)

// slackBlocksValidateURL is the Slack method that checks Block Kit blocks. It
// needs no token.
const slackBlocksValidateURL = "https://slack.com/api/blocks.validate"

// slackCheckTimeout is the longest time that a mutation waits for Slack.
const slackCheckTimeout = 5 * time.Second

// slackAnswerLimit is the largest answer of Slack, in bytes, that a mutation
// reads.
const slackAnswerLimit = 1 << 20

// slackBlocksChecker checks the blocks of a slack_block_kit form with Slack.
type slackBlocksChecker struct {
	client *http.Client
	url    string
}

// slackValidateAnswer is the answer of blocks.validate.
type slackValidateAnswer struct {
	OK     bool   `json:"ok"`
	Error  string `json:"error"`
	Errors []struct {
		Message string `json:"message"`
		Pointer string `json:"pointer"`
	} `json:"errors"`
}

// check sends the blocks of f, as written, to Slack. It returns an error only
// when Slack answers invalid_blocks or invalid_view. Slack answers
// invalid_view for the view of a modal form. For each other result that is not
// ok, such as no connection, a timeout or a rate limit, it writes a log entry
// and returns nil, so the form saves.
func (c *slackBlocksChecker) check(ctx context.Context, f *task.SlackBlockKitForm) error {
	name, value, err := f.SlackValidateParam()
	if err != nil {
		// Slack cannot check a form with no valid surface, or a modal form
		// with no title, no submit or no submit text. The checks of mesh
		// reject it.
		return nil
	}
	answer, err := c.validate(ctx, name, value)
	if err != nil {
		log.Info(ctx, "Slack check of the blocks unverified; the form saves", "error", err)
		return nil
	}
	if answer.OK {
		return nil
	}
	if answer.Error != "invalid_blocks" && answer.Error != "invalid_view" {
		log.Info(ctx, "Slack check of the blocks unverified; the form saves", "slackError", answer.Error)
		return nil
	}
	msg := "slack_block_kit form: Slack does not accept the blocks"
	var problems []string
	for _, e := range answer.Errors {
		if e.Pointer == "" {
			problems = append(problems, e.Message)
		} else {
			problems = append(problems, fmt.Sprintf("%s (at %s)", e.Message, e.Pointer))
		}
	}
	if len(problems) > 0 {
		msg += ": " + strings.Join(problems, "; ")
	}
	return perrors.Enhanced(errors.New(msg)).WithCategory(perrors.ErrorCategoryValidation).WithUserMessage(msg)
}

// validate sends one form field to blocks.validate, with no token, and reads
// the answer.
func (c *slackBlocksChecker) validate(ctx context.Context, name, value string) (*slackValidateAnswer, error) {
	body := url.Values{name: {value}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d from Slack", resp.StatusCode)
	}
	var answer slackValidateAnswer
	if err := json.NewDecoder(io.LimitReader(resp.Body, slackAnswerLimit)).Decode(&answer); err != nil {
		return nil, fmt.Errorf("read the answer of Slack: %w", err)
	}
	return &answer, nil
}

// checkTaskUIFormsWithSlack checks the slack_block_kit form in forms with
// Slack, if checkWithSlack is true. It makes one call at most. A form that
// does not parse is left to the resolver, which rejects it.
func (r *Resolver) checkTaskUIFormsWithSlack(ctx context.Context, checkWithSlack bool, forms []*model.ClientTaskUIFormInput) error {
	if !checkWithSlack {
		return nil
	}
	for _, form := range taskUIFormsFromInput(forms) {
		if form.Type != task.UIFormTypeSlackBlockKit {
			continue
		}
		f, err := task.ParseSlackBlockKitForm(form.Definition)
		if err != nil {
			return nil
		}
		return r.slackBlocks.check(ctx, f)
	}
	return nil
}

// createClientTaskDefinitionPrepared is empty. The resolver does not read it.
type createClientTaskDefinitionPrepared struct{}

// prepareCreateClientTaskDefinition checks the slack_block_kit form of the
// input with Slack, if the input asks for it. It runs before the transaction
// opens, so the wait for Slack holds no write lock.
func (r *mutationResolver) prepareCreateClientTaskDefinition(ctx context.Context, input model.NewClientTaskDefinition) (createClientTaskDefinitionPrepared, error) {
	return createClientTaskDefinitionPrepared{}, r.checkTaskUIFormsWithSlack(ctx, input.CheckWithSlack, input.UIForms.Value())
}

// updateClientTaskDefinitionPrepared is empty. The resolver does not read it.
type updateClientTaskDefinitionPrepared struct{}

// prepareUpdateClientTaskDefinition checks the slack_block_kit form of the
// input with Slack, if the input asks for it. An update with no uiForms
// does not call Slack: the resolver checks the stored forms against the new
// schemas.
func (r *mutationResolver) prepareUpdateClientTaskDefinition(ctx context.Context, clientTaskDefinitionID common.EntityID[configuration.TaskDefinition], input model.UpdateClientTaskDefinition) (updateClientTaskDefinitionPrepared, error) {
	return updateClientTaskDefinitionPrepared{}, r.checkTaskUIFormsWithSlack(ctx, input.CheckWithSlack, input.UIForms.Value())
}
