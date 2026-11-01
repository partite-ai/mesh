package rest

import (
	"net/http/httptest"
	"testing"
)

// Content a client or server supplied is sent as a sandboxed download, so
// HTML or SVG cannot run script on the API's origin.
func TestContentResponseIsASandboxedDownload(t *testing.T) {
	recorder := httptest.NewRecorder()
	contentResponse{name: `page "1".html`, mediaType: "text/html", data: []byte("<script>alert(1)</script>")}.WriteResponse(recorder)

	for header, want := range map[string]string{
		"Content-Type":            "text/html",
		"X-Content-Type-Options":  "nosniff",
		"Content-Security-Policy": "sandbox; default-src 'none'",
		"Content-Disposition":     `attachment; filename="page \"1\".html"`,
	} {
		if got := recorder.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
}
