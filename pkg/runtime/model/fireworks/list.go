package fireworks

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/partite-ai/mesh/pkg/httptransport"
	"github.com/partite-ai/mesh/pkg/runtime/model/openaicompatible"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// publicAccount holds the serverless catalog every key can read.
const publicAccount = "fireworks"

// chatKinds are the model kinds the chat completions route serves. The
// catalog also lists embedding models, draft addons, and image models.
var chatKinds = map[string]bool{"HF_BASE_MODEL": true, "HF_PEFT_ADDON": true}

type deployedModelRef struct {
	// State is DEPLOYED when the deployment answers requests. The other
	// values are STATE_UNSPECIFIED, DEPLOYING, UPDATING, and UNDEPLOYING.
	State string `json:"state"`
}

type accountModel struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Kind        string `json:"kind"`
	// State is READY once the upload is complete. It says nothing about
	// whether anything serves the model.
	State string `json:"state"`
	// SupportsServerless is true when Fireworks serves the model on its
	// shared serverless capacity.
	SupportsServerless bool `json:"supportsServerless"`
	// DeployedModelRefs lists the dedicated deployments of the model.
	DeployedModelRefs []deployedModelRef `json:"deployedModelRefs"`
}

func (m accountModel) readyChatModel() bool {
	return m.State == "READY" && chatKinds[m.Kind]
}

// servedPublicly is the rule for the fireworks account. A model there is
// runnable with any key only when Fireworks serves it serverlessly; a
// dedicated deployment in that account belongs to someone else.
func servedPublicly(m accountModel) bool {
	return m.readyChatModel() && m.SupportsServerless
}

// servedForAccount is the rule for the user's own account. A model there
// is runnable when it is serverless or when one of its deployments is up.
func servedForAccount(m accountModel) bool {
	if !m.readyChatModel() {
		return false
	}
	if m.SupportsServerless {
		return true
	}
	for _, ref := range m.DeployedModelRefs {
		if ref.State == "DEPLOYED" {
			return true
		}
	}
	return false
}

type accountModelsPage struct {
	Models        []accountModel `json:"models"`
	NextPageToken string         `json:"nextPageToken"`
}

// ListModels reads the public catalog, then the user's account when one is
// set. When the documented route fails, it reads the undocumented
// OpenAI-shaped route at the inference base instead.
func (p fireworksProvider) ListModels(ctx context.Context, c *ModelProviderConfig, secrets provider.Secrets) ([]provider.ProviderModel, error) {
	apiKey, err := provider.ReadSecret(ctx, secrets, APIKeySecret)
	if err != nil {
		return nil, err
	}
	out, err := p.listAccount(ctx, apiKey, publicAccount, servedPublicly)
	if err != nil {
		fallback, fallbackErr := openaicompatible.ListChatModels(ctx, p.inferenceBase, apiKey, nil)
		if fallbackErr != nil {
			return nil, fmt.Errorf("documented route: %w; inference route: %w", err, fallbackErr)
		}
		return fallback, nil
	}
	if c.AccountID != "" && c.AccountID != publicAccount {
		own, err := p.listAccount(ctx, apiKey, c.AccountID, servedForAccount)
		if err != nil {
			return nil, err
		}
		out = append(out, own...)
	}
	return out, nil
}

func (p fireworksProvider) listAccount(ctx context.Context, apiKey, account string, include func(accountModel) bool) ([]provider.ProviderModel, error) {
	var out []provider.ProviderModel
	token := ""
	for {
		page, err := p.fetchPage(ctx, apiKey, account, token)
		if err != nil {
			return nil, err
		}
		for _, m := range page.Models {
			if !include(m) {
				continue
			}
			name := m.DisplayName
			if name == "" {
				name = m.Name
			}
			out = append(out, provider.ProviderModel{ID: m.Name, DisplayName: name})
		}
		// A next page token equal to the one just used means the server is
		// not advancing. Stop here instead of looping forever.
		if page.NextPageToken == "" || page.NextPageToken == token {
			return out, nil
		}
		token = page.NextPageToken
	}
}

func (p fireworksProvider) fetchPage(ctx context.Context, apiKey, account, pageToken string) (*accountModelsPage, error) {
	q := url.Values{"pageSize": {"200"}}
	if pageToken != "" {
		q.Set("pageToken", pageToken)
	}
	endpoint := fmt.Sprintf("%s/v1/accounts/%s/models?%s", p.apiBase, url.PathEscape(account), q.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := (&http.Client{Transport: httptransport.Shared}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("list Fireworks models: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &provider.HTTPStatusError{
			StatusCode: resp.StatusCode,
			Message:    fmt.Sprintf("list Fireworks models for account %s: %s: %s", account, resp.Status, body),
		}
	}
	var page accountModelsPage
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, fmt.Errorf("read Fireworks model list: %w", err)
	}
	return &page, nil
}
