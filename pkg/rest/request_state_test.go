package rest

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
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
		{"completed with a task open", func(f *requestFixture) {
			f.add(conversation.RequestOutputTypeTask, taskData("which?"), noReply)
			f.add(conversation.RequestOutputTypeResponse, serializable.NewMap(), noReply)
		}, "completed", func(t *testing.T, got map[string]any) {
			if _, ok := got["tasks"]; ok {
				t.Errorf("tasks = %v, want none", got["tasks"])
			}
		}},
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
			// A listed request reads only the outputs that give it its
			// status, and says the same.
			page, listResp := f.listRequests(t, "")
			if listResp != nil {
				t.Fatalf("listing the requests: %T", listResp)
			}
			if listed := page["requests"].([]any); len(listed) != 1 || !reflect.DeepEqual(listed[0], encoded) {
				t.Errorf("listed %v, want %v", listed, encoded)
			}
		})
	}
}

// listRequests lists the requests of the fixture's conversation, with query
// as the URL's query.
func (f *requestFixture) listRequests(t *testing.T, query string) (map[string]any, response) {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/conversations/"+f.convo.ID()+"/requests"+query, nil)
	r.SetPathValue("conversation_id", f.convo.ID())
	resp, err := tx.DoTx(context.Background(), f.api.db, &tx.Opts{ReadOnly: true}, func(ctx context.Context) (response, error) {
		return f.api.handleListRequests(r.WithContext(ctx)), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	listed, ok := resp.(jsonResponse)
	if !ok {
		return nil, resp
	}
	return encode(t, listed.data), nil
}

// Requests are listed oldest first, ten to a page unless limit says otherwise,
// and next starts the page after.
func TestRequestsAreListedAPageAtATime(t *testing.T) {
	f := newRequestFixture(t)
	ids := []string{f.req.ID.ExternalRepresentation()}
	for i := range 11 {
		req, err := tx.DoTx(context.Background(), f.api.db, nil, func(ctx context.Context) (*convdb.ConversationRequest, error) {
			req, err := f.api.convoStore.AddRequest(ctx, f.convo.InternalID, serializable.NewMap(), nil)
			if err != nil || i != 1 {
				return req, err
			}
			_, err = f.api.convoStore.AddRequestOutput(ctx, f.convo.InternalID, req.ID, optional.Optional[convdb.NotificationChannelID]{}, conversation.RequestOutputTypeResponse, serializable.NewMap(), nil, noReply)
			return req, err
		})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, req.ID.ExternalRepresentation())
	}
	listedIDs := func(page map[string]any) []string {
		var got []string
		for _, req := range page["requests"].([]any) {
			got = append(got, req.(map[string]any)["id"].(string))
		}
		return got
	}

	first, resp := f.listRequests(t, "")
	if resp != nil {
		t.Fatalf("first page: %T", resp)
	}
	if got := listedIDs(first); !slices.Equal(got, ids[:10]) || first["next"] != ids[9] {
		t.Errorf("first page %v, next %v; want %v, next %v", got, first["next"], ids[:10], ids[9])
	}
	// Only the third request has a response.
	for i, req := range first["requests"].([]any) {
		want := requestStatusRunning
		if i == 2 {
			want = requestStatusCompleted
		}
		if got := req.(map[string]any)["status"]; got != want {
			t.Errorf("request %d is %v, want %v", i, got, want)
		}
	}
	last, resp := f.listRequests(t, "?after="+ids[9])
	if resp != nil {
		t.Fatalf("last page: %T", resp)
	}
	if got, next := listedIDs(last), last["next"]; !slices.Equal(got, ids[10:]) || next != nil {
		t.Errorf("last page %v, next %v; want %v and no next", got, next, ids[10:])
	}
	exact, resp := f.listRequests(t, "?limit=2&after="+ids[9])
	if resp != nil {
		t.Fatalf("a page of the last two: %T", resp)
	}
	if got, next := listedIDs(exact), exact["next"]; !slices.Equal(got, ids[10:]) || next != nil {
		t.Errorf("a page of the last two %v, next %v; want %v and no next", got, next, ids[10:])
	}
	short, resp := f.listRequests(t, "?limit=3&after="+ids[0])
	if resp != nil {
		t.Fatalf("a page of three: %T", resp)
	}
	if got := listedIDs(short); !slices.Equal(got, ids[1:4]) || short["next"] != ids[3] {
		t.Errorf("a page of three %v, next %v; want %v, next %v", got, short["next"], ids[1:4], ids[3])
	}

	for _, query := range []string{"?limit=0", "?limit=101", "?limit=many", "?after=not-a-request"} {
		if _, resp := f.listRequests(t, query); resp == nil {
			t.Errorf("%s was accepted", query)
		} else if _, ok := resp.(parameterErrorResponse); !ok {
			t.Errorf("%s: %T, want a parameter error", query, resp)
		}
	}
}

// A listed request shows its first five open tasks, oldest first.
func TestAListedRequestShowsFiveOpenTasks(t *testing.T) {
	f := newRequestFixture(t)
	var open []string
	for i := range 8 {
		task := f.add(conversation.RequestOutputTypeTask, taskData("which?"), noReply)
		if i == 1 {
			f.add(conversation.RequestOutputTypeTaskResponse, serializable.NewMap(), optional.Of(task.ID))
			continue
		}
		open = append(open, conversation.RequestOutputID(task.ID).ExternalRepresentation())
	}
	page, resp := f.listRequests(t, "")
	if resp != nil {
		t.Fatalf("listing the requests: %T", resp)
	}
	listed := page["requests"].([]any)[0].(map[string]any)
	var shown []string
	for _, task := range listed["tasks"].([]any) {
		shown = append(shown, task.(map[string]any)["id"].(string))
	}
	if listed["status"] != requestStatusWaiting || !slices.Equal(shown, open[:5]) {
		t.Errorf("status %v, tasks %v; want waiting, tasks %v", listed["status"], shown, open[:5])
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
