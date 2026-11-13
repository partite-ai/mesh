package oauth

import (
	"context"
	"html/template"
	"net/http"

	"github.com/partite-ai/mesh/pkg/log"
)

// maxCallbackBodyBytes limits a form_post body. It carries the parameters a
// provider would otherwise put in the redirect URL, which are a few KB at most.
const maxCallbackBodyBytes = 64 << 10

// CallbackHandler is the HTTP endpoint OAuth providers redirect to after a
// user grants (or denies) access. Mounted at a single path (mesh uses
// `/oauth/callback`) and shared across subsystems — the exchange ID in
// `state` is sufficient to look up the pending exchange regardless of which
// subsystem started it.
type CallbackHandler struct {
	store      ExchangeStore
	httpClient *http.Client
}

// NewCallbackHandler returns an http.Handler that consumes provider
// redirects. The handler:
//
//  1. Pulls `state`, `code`, `error`, `error_description` from the query, or
//     from a URL-encoded body when the provider uses form_post.
//  2. Calls CompleteAuthorizationCodeExchange.
//  3. Renders a small HTML page that posts an `oauth_complete` or
//     `oauth_failed` message to window.opener and closes the tab.
//
// It opens no transaction: the exchange store is not the database, and a
// transaction would be held for the whole token request.
//
// httpClient makes the token request. The provider that started the flow
// names the token endpoint, so it needs the same limits as other calls to
// addresses that users choose.
func NewCallbackHandler(store ExchangeStore, httpClient *http.Client) http.Handler {
	return &CallbackHandler{store: store, httpClient: httpClient}
}

func (h *CallbackHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Anyone can call this, so the body is limited, and ParseForm reads only a
	// URL-encoded body (form_post), never a multipart one.
	r.Body = http.MaxBytesReader(w, r.Body, maxCallbackBodyBytes)
	if err := r.ParseForm(); err != nil {
		log.Error(r.Context(), "oauth callback: failed to read the form", "error", err)
		renderCallbackResult(r.Context(), w, "", true)
		return
	}
	code := r.Form.Get("code")
	state := r.Form.Get("state")
	errorMsg := r.Form.Get("error")
	errorDescription := r.Form.Get("error_description")
	iss := r.Form.Get("iss")

	failed := errorMsg != ""

	if err := CompleteAuthorizationCodeExchange(r.Context(), h.httpClient, h.store, code, state, errorMsg, errorDescription, iss); err != nil {
		log.Error(r.Context(), "oauth callback: failed to complete authentication", "error", err)
		failed = true
	}

	renderCallbackResult(r.Context(), w, state, failed)
}

func renderCallbackResult(ctx context.Context, w http.ResponseWriter, state string, failed bool) {
	payload := map[string]string{"type": "oauth_complete"}
	title := "Authentication Complete"
	status := http.StatusOK
	if failed {
		payload["type"] = "oauth_failed"
		title = "Authentication Failed"
		status = http.StatusBadRequest
	}
	if state != "" {
		payload["state"] = state
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := callbackTmpl.Execute(w, struct {
		Title   string
		Payload map[string]string
	}{Title: title, Payload: payload}); err != nil {
		log.Error(ctx, "oauth callback: render result", "error", err)
	}
}

// callbackTmpl renders the post-redirect HTML. The {{.Payload}} expansion
// inside the <script> block gets JS-safe escaping from html/template, so an
// adversarial `state` can't break out of the script context.
var callbackTmpl = template.Must(template.New("callback").Parse(`<!doctype html>
<html>
<head><meta charset="utf-8"><title>{{.Title}}</title></head>
<body>
<script>
(function(){
  var payload = {{.Payload}};
  try { if (window.opener) window.opener.postMessage(payload, '*'); } catch (e) {}
  try { window.close(); } catch (e) {}
})();
</script>
<h1>{{.Title}}</h1>
<p>You can close this tab.</p>
</body>
</html>
`))
