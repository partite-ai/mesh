package rest

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	convdb "github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// requestFixture is a conversation with one request, and a way to add outputs
// to the request.
type requestFixture struct {
	api   *ConversationAPI
	convo *runtime.Conversation
	req   *convdb.ConversationRequest
	add   func(typ conversation.RequestOutputType, data serializable.Value, inReplyTo optional.Optional[convdb.ConversationRequestOutputID]) *convdb.ConversationRequestOutput
}

func newRequestFixture(t *testing.T) *requestFixture {
	t.Helper()
	ctx := context.Background()
	cs, txDB := setupConversationStore(t)
	convo, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*runtime.Conversation, error) {
		return cs.NewConversation(ctx, "mesh-1", "v1")
	})
	if err != nil {
		t.Fatal(err)
	}
	req, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*convdb.ConversationRequest, error) {
		return cs.AddRequest(ctx, convo.InternalID, serializable.NewMap(serializable.ObjectProperty{Key: "question", Value: serializable.VString("hi")}), nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	return &requestFixture{
		api:   &ConversationAPI{db: txDB, convoStore: cs},
		convo: convo,
		req:   req,
		add: func(typ conversation.RequestOutputType, data serializable.Value, inReplyTo optional.Optional[convdb.ConversationRequestOutputID]) *convdb.ConversationRequestOutput {
			t.Helper()
			out, err := tx.DoTx(ctx, txDB, nil, func(ctx context.Context) (*convdb.ConversationRequestOutput, error) {
				return cs.AddRequestOutput(ctx, convo.InternalID, req.ID, optional.Optional[convdb.NotificationChannelID]{}, typ, data, nil, inReplyTo)
			})
			if err != nil {
				t.Fatal(err)
			}
			return out
		},
	}
}

func (f *requestFixture) requestID() conversation.RequestID {
	return conversation.RequestID(f.req.ID.ExternalRepresentation())
}

var noReply = optional.Optional[convdb.ConversationRequestOutputID]{}

func taskData(question string) serializable.Value {
	return serializable.NewMap(
		serializable.ObjectProperty{Key: "task_type", Value: serializable.VString("ask_question")},
		serializable.ObjectProperty{Key: "input", Value: serializable.NewMap(serializable.ObjectProperty{Key: "question", Value: serializable.VString(question)})},
		serializable.ObjectProperty{Key: "output_schema", Value: serializable.NewMap()},
	)
}

// encode turns a representation into plain JSON values, as a client reads it.
func encode(t *testing.T, v any) map[string]any {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// A request's status is what its outputs say: running, waiting on an open
// task, or ended by a response, an error or a cancellation. An answered task
// is not open.
func TestRequestRepresentationStatus(t *testing.T) {
	for _, tc := range []struct {
		name   string
		build  func(f *requestFixture)
		status string
		check  func(t *testing.T, got map[string]any)
	}{
		{"running", func(f *requestFixture) {
			f.add(conversation.RequestOutputTypeThinking, serializable.VString("hmm"), noReply)
		}, "running", nil},
		{"waiting", func(f *requestFixture) {
			f.add(conversation.RequestOutputTypeTask, taskData("which?"), noReply)
		}, "waiting", func(t *testing.T, got map[string]any) {
			tasks, _ := got["tasks"].([]any)
			task, _ := tasks[0].(map[string]any)
			clientTask, _ := task["client_task"].(map[string]any)
			if len(tasks) != 1 || task["kind"] != "client_task" || clientTask["name"] != "ask_question" || task["id"] == "" {
				t.Errorf("tasks = %v", got["tasks"])
			}
		}},
		{"answered task", func(f *requestFixture) {
			task := f.add(conversation.RequestOutputTypeTask, taskData("which?"), noReply)
			f.add(conversation.RequestOutputTypeTaskResponse, serializable.NewMap(), optional.Of(task.ID))
		}, "running", func(t *testing.T, got map[string]any) {
			if _, ok := got["tasks"]; ok {
				t.Errorf("tasks = %v, want none", got["tasks"])
			}
		}},
		{"completed", func(f *requestFixture) {
			f.add(conversation.RequestOutputTypeResponse, serializable.NewMap(serializable.ObjectProperty{Key: "answer", Value: serializable.VString("hello")}), noReply)
		}, "completed", func(t *testing.T, got map[string]any) {
			if got["response"].(map[string]any)["answer"] != "hello" {
				t.Errorf("response = %v", got["response"])
			}
		}},
		{"failed", func(f *requestFixture) {
			f.add(conversation.RequestOutputTypeError, serializable.VString("the model refused"), noReply)
		}, "failed", func(t *testing.T, got map[string]any) {
			if got["error"] != "the model refused" {
				t.Errorf("error = %v", got["error"])
			}
		}},
		{"cancelled", func(f *requestFixture) {
			f.add(conversation.RequestOutputTypeCancelled, serializable.VString("request was cancelled"), noReply)
		}, "cancelled", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRequestFixture(t)
			tc.build(f)
			got, resp := tx.DoTx(context.Background(), f.api.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (map[string]any, error) {
				got, resp := f.api.requestJSON(ctx, f.convo, f.requestID())
				if resp != nil {
					t.Fatalf("requestJSON: %T", resp)
				}
				return got, nil
			})
			if resp != nil {
				t.Fatal(resp)
			}
			encoded := encode(t, got)
			if encoded["status"] != tc.status || encoded["input"].(map[string]any)["question"] != "hi" || encoded["id"] != f.req.ID.ExternalRepresentation() {
				t.Errorf("request = %v, want status %s", encoded, tc.status)
			}
			if tc.check != nil {
				tc.check(t, encoded)
			}
		})
	}
}

// A wait ends when the request leaves running: here, when a task arrives.
func TestWaitForRequestEndsWhenATaskArrives(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newRequestFixture(t)
		result := make(chan map[string]any, 1)
		start := time.Now()
		go func() {
			got, _ := f.api.waitForRequest(context.Background(), f.convo, f.requestID(), 30*time.Second)
			result <- got
		}()
		synctest.Wait()
		time.Sleep(5 * time.Second)
		f.add(conversation.RequestOutputTypeTask, taskData("which?"), noReply)
		got := <-result
		if got["status"] != requestStatusWaiting || time.Since(start) != 5*time.Second {
			t.Errorf("status %v after %v, want waiting after 5s", got["status"], time.Since(start))
		}
	})
}

// A request still running when the wait ends is reported as running.
func TestWaitForRequestReportsRunningWhenTheWaitEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newRequestFixture(t)
		start := time.Now()
		got, resp := f.api.waitForRequest(context.Background(), f.convo, f.requestID(), 2*time.Second)
		if resp != nil {
			t.Fatalf("waitForRequest: %T", resp)
		}
		if got["status"] != requestStatusRunning || time.Since(start) != 2*time.Second {
			t.Errorf("status %v after %v, want running after 2s", got["status"], time.Since(start))
		}
	})
}

func TestRequestWait(t *testing.T) {
	for _, tc := range []struct {
		query string
		want  time.Duration
		bad   bool
	}{
		{"", 0, false},
		{"?wait=10", 10 * time.Second, false},
		{"?wait=0", 0, false},
		{"?wait=600", maxRequestWait, false},
		{"?wait=soon", 0, true},
		{"?wait=-1", 0, true},
	} {
		r := httptest.NewRequest(http.MethodGet, "/"+tc.query, nil)
		got, resp := requestWait(r)
		if got != tc.want || (resp != nil) != tc.bad {
			t.Errorf("%q: %v, refused %v; want %v, refused %v", tc.query, got, resp != nil, tc.want, tc.bad)
		}
	}
}

// A stream starts with a started event that has no event ID, then the
// request's events named by their type, and resumes after Last-Event-ID.
func TestStreamRequestEvents(t *testing.T) {
	f := newRequestFixture(t)
	first := f.add(conversation.RequestOutputTypeThinking, serializable.VString("hmm"), noReply)
	f.add(conversation.RequestOutputTypeResponse, serializable.NewMap(), noReply)

	read := func(after optional.Optional[conversation.RequestOutputID]) []string {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		w := httptest.NewRecorder()
		f.api.streamRequestEvents(w, r, f.convo, f.requestID(), "text/event-stream", http.StatusOK, after)
		var lines []string
		scanner := bufio.NewScanner(strings.NewReader(w.Body.String()))
		for scanner.Scan() {
			if line := scanner.Text(); strings.HasPrefix(line, "event: ") || strings.HasPrefix(line, "id: ") {
				lines = append(lines, line)
			}
		}
		return lines
	}

	firstID := conversation.RequestOutputID(first.ID).ExternalRepresentation()
	got := read(optional.Optional[conversation.RequestOutputID]{})
	want := []string{"event: started", "id: " + firstID, "event: thinking"}
	if len(got) != 5 || strings.Join(got[:3], "|") != strings.Join(want, "|") || got[4] != "event: response" {
		t.Errorf("events = %v", got)
	}

	resumed := read(optional.Of(conversation.RequestOutputID(first.ID)))
	if len(resumed) != 3 || resumed[0] != "event: started" || resumed[2] != "event: response" {
		t.Errorf("resumed events = %v", resumed)
	}
}

// A request's error is named request_error in SSE, so a browser does not take
// it for a failed connection. Its type stays error.
func TestStreamRequestEventsNamesAnErrorRequestError(t *testing.T) {
	f := newRequestFixture(t)
	f.add(conversation.RequestOutputTypeError, serializable.VString("boom"), noReply)

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	f.api.streamRequestEvents(w, r, f.convo, f.requestID(), "text/event-stream", http.StatusOK, optional.Optional[conversation.RequestOutputID]{})
	body := w.Body.String()
	if !strings.Contains(body, "event: request_error\n") || !strings.Contains(body, `"type":"error"`) {
		t.Errorf("stream = %s", body)
	}
}

// A task event gives the task's kind, and its details under the kind, as the
// request's tasks list does. A task written before tasks had kinds is a
// client task.
func TestRequestOutputJSONGivesTheTaskKind(t *testing.T) {
	output := conversation.RequestOutput{OutputType: conversation.RequestOutputTypeTask, Data: taskData("Ship it?")}
	data, _ := encode(t, requestOutputJSON(output))["data"].(map[string]any)
	clientTask, _ := data["client_task"].(map[string]any)
	if data["kind"] != "client_task" || clientTask["name"] != "ask_question" || clientTask["input"] == nil || data["task_type"] != nil {
		t.Errorf("data = %v, want a client task named ask_question", data)
	}
}
