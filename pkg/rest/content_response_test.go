package rest

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/partite-ai/optional"
)

// closeRecorder is a body that records it was closed.
type closeRecorder struct {
	io.Reader
	closed bool
}

func (c *closeRecorder) Close() error {
	c.closed = true
	return nil
}

// Content a client or server supplied is sent as a sandboxed download, so
// HTML or SVG cannot run script on the API's origin. It is copied from its
// body as it is written, with its length when that is known, and the body is
// closed.
func TestContentResponseIsASandboxedDownload(t *testing.T) {
	const content = "<script>alert(1)</script>"
	body := &closeRecorder{Reader: strings.NewReader(content)}
	recorder := httptest.NewRecorder()
	contentResponse{name: `page "1".html`, mediaType: "text/html", size: optional.Of(int64(len(content))), body: body}.WriteResponse(recorder)

	for header, want := range map[string]string{
		"Content-Type":            "text/html",
		"Content-Length":          "25",
		"X-Content-Type-Options":  "nosniff",
		"Content-Security-Policy": "sandbox; default-src 'none'",
		"Content-Disposition":     `attachment; filename="page \"1\".html"`,
	} {
		if got := recorder.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	if recorder.Body.String() != content {
		t.Errorf("body = %q, want the content", recorder.Body.String())
	}
	if !body.closed {
		t.Error("the content's body was not closed")
	}
}
