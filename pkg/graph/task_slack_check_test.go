package graph

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/99designs/gqlgen/client"
	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/runtime/task"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// confirmTaskSlackForm fits confirmTaskInput and confirmTaskOutput.
const confirmTaskSlackForm = `{"open": {"surface": "message", "blocks": [
  {"type": "section", "block_id": "question", "text": {"type": "mrkdwn", "text": "Question"}},
  {"type": "actions", "block_id": "buttons", "elements": [
    {"type": "button", "action_id": "yes", "text": {"type": "plain_text", "text": "Yes"}},
    {"type": "button", "action_id": "no", "text": {"type": "plain_text", "text": "No"}}]}],
 "overlays": {"question": {"/text/text": "input.question"}},
 "outputs": {"yes": {"confirmed": true}, "no": {"confirmed": false}}}}`

// confirmTaskSlackModalForm is a modal form that fits confirmTaskInput and
// confirmTaskOutput.
const confirmTaskSlackModalForm = `{"open": {"surface": "modal", "title": "Confirm", "blocks": [
  {"type": "section", "block_id": "question", "text": {"type": "mrkdwn", "text": "Question"}}],
 "overlays": {"question": {"/text/text": "input.question"}},
 "submit": {"text": "Yes", "output": {"confirmed": true}}}}`

const slackInvalidBlocksAnswer = `{"ok": false, "error": "invalid_blocks",
 "errors": [{"code": "missing_field", "message": "missing required field: text", "pointer": "/0/text"}]}`

const slackInvalidViewAnswer = `{"ok": false, "error": "invalid_view",
 "errors": [{"code": "invalid_value", "message": "must be more than 0 characters", "pointer": "/title/text"}]}`

// fakeSlack is a test server in the place of blocks.validate. It records the
// requests it gets, and answers each with answer.
type fakeSlack struct {
	mu       sync.Mutex
	requests []*http.Request
	forms    []map[string][]string
	answer   http.HandlerFunc
}

// useFakeSlack points the checker of r to a new fakeSlack that answers with
// answer.
func useFakeSlack(t *testing.T, r *Resolver, answer string) *fakeSlack {
	t.Helper()
	f := &fakeSlack{answer: func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(answer))
	}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	r.slackBlocks = &slackBlocksChecker{client: srv.Client(), url: srv.URL}
	return f
}

func (f *fakeSlack) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	_ = req.ParseForm()
	f.mu.Lock()
	f.requests = append(f.requests, req)
	f.forms = append(f.forms, req.PostForm)
	f.mu.Unlock()
	f.answer(w, req)
}

func (f *fakeSlack) requestCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func TestSlackCheck(t *testing.T) {
	tests := []struct {
		name      string
		form      string // confirmTaskSlackForm if empty
		answer    http.HandlerFunc
		timeout   time.Duration
		wantErr   []string
		wantField string // "blocks" if empty
	}{
		{name: "ok", answer: answerWith(http.StatusOK, `{"ok":true}`)},
		{name: "invalid_blocks", answer: answerWith(http.StatusOK, slackInvalidBlocksAnswer),
			wantErr: []string{"missing required field: text", "/0/text"}},
		{name: "invalid_view", form: confirmTaskSlackModalForm, answer: answerWith(http.StatusOK, slackInvalidViewAnswer),
			wantErr: []string{"must be more than 0 characters", "/title/text"}, wantField: "view"},
		{name: "rate limit", answer: answerWith(http.StatusOK, `{"ok":false,"error":"ratelimited"}`)},
		{name: "status 500", answer: answerWith(http.StatusInternalServerError, "oops")},
		{name: "not JSON", answer: answerWith(http.StatusOK, "<html>")},
		{name: "answer over 1 MiB", answer: answerWith(http.StatusOK,
			`{"ok":false,"error":"invalid_blocks","errors":[{"message":"`+strings.Repeat("x", 1<<20)+`"}]}`)},
		{name: "timeout", timeout: 50 * time.Millisecond, answer: func(w http.ResponseWriter, req *http.Request) {
			select {
			case <-req.Context().Done():
			case <-time.After(time.Second):
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			definition, field := tt.form, tt.wantField
			if definition == "" {
				definition = confirmTaskSlackForm
			}
			if field == "" {
				field = "blocks"
			}
			form, err := task.ParseSlackBlockKitForm(definition)
			if err != nil {
				t.Fatal(err)
			}
			f := &fakeSlack{answer: tt.answer}
			srv := httptest.NewServer(f)
			defer srv.Close()
			c := srv.Client()
			c.Timeout = tt.timeout
			checker := &slackBlocksChecker{client: c, url: srv.URL}

			err = checker.check(context.Background(), form)
			if len(tt.wantErr) == 0 && err != nil {
				t.Errorf("error = %v, want none", err)
			}
			for _, want := range tt.wantErr {
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("error = %v, want one that contains %q", err, want)
				}
			}

			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.requests) != 1 {
				t.Fatalf("%d requests, want 1", len(f.requests))
			}
			req := f.requests[0]
			if req.Method != http.MethodPost {
				t.Errorf("method = %s, want POST", req.Method)
			}
			if got := req.Header.Get("Authorization"); got != "" {
				t.Errorf("Authorization = %q, want none", got)
			}
			if len(f.forms[0]) != 1 || len(f.forms[0][field]) != 1 {
				t.Errorf("form = %v, want one %s field and no other", f.forms[0], field)
			}
			if values := f.forms[0][field]; len(values) == 1 && !json.Valid([]byte(values[0])) {
				t.Errorf("%s = %q, want JSON", field, values[0])
			}
		})
	}
}

func answerWith(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

func newConfirmTaskWithSlackForm(checkWithSlack bool, forms ...*model.ClientTaskUIFormInput) model.NewClientTaskDefinition {
	return model.NewClientTaskDefinition{
		Name:              "confirm",
		Description:       "Ask the user to confirm.",
		InputMessageType:  confirmTaskInput,
		OutputMessageType: confirmTaskOutput,
		UIForms:           graphql.OmittableOf(forms),
		CheckWithSlack:    checkWithSlack,
	}
}

func TestCheckWithSlackOnCreate(t *testing.T) {
	slackForm := &model.ClientTaskUIFormInput{Type: model.ClientTaskUIFormTypeSLACkBlockKit, Definition: confirmTaskSlackForm}
	a2uiForm := &model.ClientTaskUIFormInput{Type: model.ClientTaskUIFormTypeA2ui, Definition: confirmTaskForm}
	tests := []struct {
		name         string
		input        model.NewClientTaskDefinition
		wantRequests int
		wantErr      string
	}{
		{"not asked", newConfirmTaskWithSlackForm(false, slackForm), 0, ""},
		{"Slack rejects the blocks", newConfirmTaskWithSlackForm(true, slackForm), 1, "Slack does not accept the blocks"},
		{"no Slack form", newConfirmTaskWithSlackForm(true, a2uiForm), 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := taskTestResolver(t)
			slack := useFakeSlack(t, r, slackInvalidBlocksAnswer)

			_, err := (&mutationResolver{r}).prepareCreateClientTaskDefinition(context.Background(), tt.input)
			checkErrContains(t, err, tt.wantErr)
			if got := slack.requestCount(); got != tt.wantRequests {
				t.Errorf("%d requests to Slack, want %d", got, tt.wantRequests)
			}
		})
	}
}

func TestCheckWithSlackOnUpdate(t *testing.T) {
	tests := []struct {
		name         string
		input        model.UpdateClientTaskDefinition
		wantRequests int
	}{
		{"no uiForms", model.UpdateClientTaskDefinition{
			Description:    graphql.OmittableOf(new("Confirm an action.")),
			CheckWithSlack: true,
		}, 0},
		{"a Slack form in uiForms", model.UpdateClientTaskDefinition{
			UIForms:        graphql.OmittableOf([]*model.ClientTaskUIFormInput{{Type: model.ClientTaskUIFormTypeSLACkBlockKit, Definition: confirmTaskSlackForm}}),
			CheckWithSlack: true,
		}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := taskTestResolver(t)
			slack := useFakeSlack(t, r, `{"ok":true}`)

			var id configuration.TaskDefinitionID
			_, err := (&mutationResolver{r}).prepareUpdateClientTaskDefinition(context.Background(), id, tt.input)
			if err != nil {
				t.Fatal(err)
			}
			if got := slack.requestCount(); got != tt.wantRequests {
				t.Errorf("%d requests to Slack, want %d", got, tt.wantRequests)
			}
		})
	}
}

// An update that changes the output schema and gives no uiForms keeps the
// stored forms, so they must fit the new schema. The update does not send the
// stored form to Slack.
func TestUpdateRefusesAStoredSlackFormThatNoLongerFits(t *testing.T) {
	r := taskTestResolver(t)
	slack := useFakeSlack(t, r, `{"ok":true}`)
	m := &mutationResolver{r}

	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	created, err := m.CreateClientTaskDefinition(ctx, newConfirmTaskWithSlackForm(false,
		&model.ClientTaskUIFormInput{Type: model.ClientTaskUIFormTypeSLACkBlockKit, Definition: confirmTaskSlackForm}))
	if err != nil {
		t.Fatal(err)
	}

	update := model.UpdateClientTaskDefinition{
		OutputMessageType: graphql.OmittableOf(&serializable.TMap{Properties: serializable.TProperties{
			{Name: "confirmed", Type: &serializable.TBool{}, Required: true},
			{Name: "reason", Type: &serializable.TString{}, Required: true},
		}}),
		CheckWithSlack: true,
	}
	if _, err := m.prepareUpdateClientTaskDefinition(ctx, created.ID, update); err != nil {
		t.Fatal(err)
	}
	_, err = m.UpdateClientTaskDefinition(ctx, created.ID, update)
	checkErrContains(t, err, "slack_block_kit form")
	if got := slack.requestCount(); got != 0 {
		t.Errorf("%d requests to Slack, want 0", got)
	}
}

// A modal form with no title or no submit text does not go to Slack. The
// prepare method gives no error, and the resolver rejects the form with the
// rule of mesh.
func TestIncompleteModalIsNotSentToSlack(t *testing.T) {
	tests := []struct {
		name       string
		definition string
		wantErr    string
	}{
		{"no title", strings.Replace(confirmTaskSlackModalForm, `"title": "Confirm", `, "", 1), `a modal form needs "title"`},
		{"empty submit text", strings.Replace(confirmTaskSlackModalForm, `"text": "Yes"`, `"text": ""`, 1), `a modal form needs "submit.text"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := taskTestResolver(t)
			slack := useFakeSlack(t, r, `{"ok":true}`)
			m := &mutationResolver{r}
			input := newConfirmTaskWithSlackForm(true, &model.ClientTaskUIFormInput{
				Type:       model.ClientTaskUIFormTypeSLACkBlockKit,
				Definition: tt.definition,
			})

			if _, err := m.prepareCreateClientTaskDefinition(context.Background(), input); err != nil {
				t.Fatal(err)
			}
			if got := slack.requestCount(); got != 0 {
				t.Errorf("%d requests to Slack, want 0", got)
			}

			ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer done()
			_, err = m.CreateClientTaskDefinition(ctx, input)
			checkErrContains(t, err, tt.wantErr)
		})
	}
}

// slackTransactions is a RoundTripper that records, for each request to
// Slack, whether a transaction was open in the context of the request.
type slackTransactions struct {
	next            http.RoundTripper
	r               *Resolver
	mu              sync.Mutex
	sent            int
	withTransaction []error
}

func (s *slackTransactions) RoundTrip(req *http.Request) (*http.Response, error) {
	_, err := s.r.taskDefinitionQueries.GetTaskDefinitionByName(req.Context(), "confirm")
	s.mu.Lock()
	s.sent++
	if err == nil || errors.Is(err, sql.ErrNoRows) || !strings.Contains(err.Error(), "no transaction") {
		s.withTransaction = append(s.withTransaction, err)
	}
	s.mu.Unlock()
	return s.next.RoundTrip(req)
}

// The check by Slack runs in the prepare method, with no transaction open,
// so a slow answer from Slack holds no write lock. The resolver then writes
// the task definition in the transaction of the field.
func TestSlackCheckRunsWithNoTransactionOpen(t *testing.T) {
	r := taskTestResolver(t)
	slack := useFakeSlack(t, r, `{"ok":true}`)
	watched := &slackTransactions{next: r.slackBlocks.client.Transport, r: r}
	r.slackBlocks.client.Transport = watched

	var out struct{ CreateClientTaskDefinition struct{ ID string } }
	err := graphQLClient(r).Post(`mutation($input: NewClientTaskDefinition!) { createClientTaskDefinition(input: $input) { id } }`,
		&out, client.Var("input", map[string]any{
			"name":              "confirm",
			"description":       "Ask the user to confirm.",
			"inputMessageType":  serializable.JsonSchemaFromType(confirmTaskInput),
			"outputMessageType": serializable.JsonSchemaFromType(confirmTaskOutput),
			"uiForms":           []map[string]any{{"type": "SLACK_BLOCK_KIT", "definition": confirmTaskSlackForm}},
			"checkWithSlack":    true,
		}))
	if err != nil {
		t.Fatal(err)
	}
	if got := slack.requestCount(); got != 1 {
		t.Errorf("%d requests to Slack, want 1", got)
	}
	watched.mu.Lock()
	if watched.sent != 1 || len(watched.withTransaction) != 0 {
		t.Errorf("%d requests, want 1; %d of them with a transaction open: %v", watched.sent, len(watched.withTransaction), watched.withTransaction)
	}
	watched.mu.Unlock()
	if out.CreateClientTaskDefinition.ID == "" {
		t.Error("the task definition was not written")
	}
}

func checkErrContains(t *testing.T, err error, want string) {
	t.Helper()
	if want == "" {
		if err != nil {
			t.Errorf("error = %v, want none", err)
		}
		return
	}
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v, want one that contains %q", err, want)
	}
}
