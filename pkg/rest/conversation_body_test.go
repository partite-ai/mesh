package rest

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A route picks its own version; a mesh names exactly one of version,
// version_label and latest, so the latest version is never used by accident.
func TestCreateConversationTarget(t *testing.T) {
	for _, tc := range []struct {
		body  string
		param string
	}{
		{`{"route_id":"crte_1"}`, ""},
		{`{"mesh":{"id":"cmsh_1","version":3}}`, ""},
		{`{"mesh":{"id":"cmsh_1","version_label":"prod"}}`, ""},
		{`{"mesh":{"id":"cmsh_1","latest":true}}`, ""},
		{`{"mesh":{"id":"cmsh_1"}}`, "mesh"},
		{`{"mesh":{"id":"cmsh_1","version":3,"latest":true}}`, "mesh"},
		{`{"mesh":{"id":"cmsh_1","latest":false}}`, "mesh.latest"},
		{`{"mesh":{"latest":true}}`, "mesh.id"},
		{`{"mesh":{"id":"cmsh_1","latest":true},"route_id":"crte_1"}`, "mesh"},
		{`{}`, "mesh"},
	} {
		t.Run(tc.body, func(t *testing.T) {
			var body createConversationBody
			if err := json.Unmarshal([]byte(tc.body), &body); err != nil {
				t.Fatal(err)
			}
			_, _, _, _, resp := body.target()
			got := ""
			if p, ok := resp.(parameterErrorResponse); ok {
				got = p.parameter
			}
			if got != tc.param {
				t.Errorf("refused on %q, want %q", got, tc.param)
			}
		})
	}
}

// A misspelled option is refused, not ignored.
func TestReadBodyRefusesUnknownFields(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"inptu":{}}`))
	r.Header.Set("Content-Type", "application/json")
	var body createRequestBody
	_, resp := readBody(r, &body, true)
	if p, ok := resp.(parameterErrorResponse); !ok || p.parameter != "inptu" {
		t.Errorf("response = %#v, want a refusal naming inptu", resp)
	}
}

// A multipart body holds the JSON body in its params part and files in its
// attachments parts.
func TestReadBodyReadsMultipart(t *testing.T) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("params", `{"input":{"document":{"$ref":"attachment://a.txt"}}}`)
	part, _ := w.CreateFormFile("attachments", "a.txt")
	_, _ = part.Write([]byte("hello"))
	_ = w.Close()

	r := httptest.NewRequest(http.MethodPost, "/", &buf)
	r.Header.Set("Content-Type", w.FormDataContentType())
	var body createRequestBody
	files, resp := readBody(r, &body, true)
	if resp != nil {
		t.Fatalf("readBody: %#v", resp)
	}
	input, _ := parseInput(body.Input)
	if len(files) != 1 || files[0].Filename != "a.txt" || input == nil {
		t.Errorf("files %v, input %v", files, input)
	}
}

// A params part sent with a file name, as a browser sends a JSON Blob, is
// read like one without.
func TestReadBodyReadsAParamsPartWithAFileName(t *testing.T) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, _ := w.CreateFormFile("params", "blob")
	_, _ = part.Write([]byte(`{"input":{"question":"hi"}}`))
	_ = w.Close()

	r := httptest.NewRequest(http.MethodPost, "/", &buf)
	r.Header.Set("Content-Type", w.FormDataContentType())
	var body createRequestBody
	if _, resp := readBody(r, &body, true); resp != nil {
		t.Fatalf("readBody: %#v", resp)
	}
	if input, _ := parseInput(body.Input); input == nil {
		t.Error("the input was not read")
	}
}

// A misspelled mesh option is refused too.
func TestReadBodyRefusesUnknownMeshFields(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"mesh":{"id":"cmsh_1","lable":"prod"}}`))
	r.Header.Set("Content-Type", "application/json")
	var body createConversationBody
	_, resp := readBody(r, &body, true)
	if p, ok := resp.(parameterErrorResponse); !ok || p.parameter != "lable" {
		t.Errorf("response = %#v, want a refusal naming lable", resp)
	}
}

// A body over its limit is refused as too large: a JSON body over
// maxJSONBodyBytes, and a multipart body over maxMultipartBodyBytes counting
// its files.
func TestReadBodyRefusesATooLargeBody(t *testing.T) {
	jsonBody := `{"input":"` + strings.Repeat("x", maxJSONBodyBytes) + `"}`
	r := httptest.NewRequest(http.MethodPost, "/conversations/rcnv_1/requests", strings.NewReader(jsonBody))
	r.Header.Set("Content-Type", "application/json")
	var body createRequestBody
	if _, resp := readBody(r, &body, true); resp != (tooLargeResponse{maxJSONBodyBytes}) {
		t.Errorf("JSON body: response %#v, want too large", resp)
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("params", `{"input":{}}`)
	part, _ := mw.CreateFormFile("attachments", "big.bin")
	_, _ = part.Write(make([]byte, maxMultipartBodyBytes))
	_ = mw.Close()
	r = httptest.NewRequest(http.MethodPost, "/conversations/rcnv_1/requests", &buf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	if _, resp := readBody(r, &body, true); resp != (tooLargeResponse{maxMultipartBodyBytes}) {
		t.Errorf("multipart body: response %#v, want too large", resp)
	}

	w := httptest.NewRecorder()
	tooLargeResponse{maxJSONBodyBytes}.WriteResponse(w)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d, want 413", w.Code)
	}
}
