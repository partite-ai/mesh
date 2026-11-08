package oauth

import (
	"context"
	"html/template"
	"net/http"

	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/log"
)

// CallbackHandler is the HTTP endpoint OAuth providers redirect to after a
// user grants (or denies) access. Mounted at a single path (mesh uses
// `/oauth/callback`) and shared across subsystems — the exchange ID in
// `state` is sufficient to look up the pending exchange regardless of which
// subsystem started it.
type CallbackHandler struct {
	store      ExchangeStore
	db         *tx.DB
	httpClient *http.Client
}

// NewCallbackHandler returns an http.Handler that consumes provider
// redirects. The handler:
//
//  1. Pulls `state`, `code`, `error`, `error_description` from form values.
//  2. Calls CompleteAuthorizationCodeExchange in a transaction.
//  3. Renders a small HTML page that posts an `oauth_complete` or
//     `oauth_failed` message to window.opener and closes the tab.
//
// The transaction handle is plumbed in because token-exchange callbacks may
// hit the DB for other tx-bound work (currently they don't, but the previous
// MCP-specific handler did, and keeping the tx ctx makes downstream changes
// safer).
//
// httpClient makes the token request. The provider that started the flow
// names the token endpoint, so it needs the same limits as other calls to
// addresses that users choose.
func NewCallbackHandler(store ExchangeStore, db *tx.DB, httpClient *http.Client) http.Handler {
	return &CallbackHandler{store: store, db: db, httpClient: httpClient}
}

func (h *CallbackHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	code := r.FormValue("code")
	state := r.FormValue("state")
	errorMsg := r.FormValue("error")
	errorDescription := r.FormValue("error_description")
	iss := r.FormValue("iss")

	failed := errorMsg != ""

	ctx, commit, done, err := h.db.TransactionCtx(r.Context(), nil)
	if err != nil {
		log.Error(r.Context(), "oauth callback: failed to start transaction", "error", err)
		renderCallbackResult(r.Context(), w, state, true)
		return
	}
	defer done()

	if err := CompleteAuthorizationCodeExchange(ctx, h.httpClient, h.store, code, state, errorMsg, errorDescription, iss); err != nil {
		log.Error(r.Context(), "oauth callback: failed to complete authentication", "error", err)
		failed = true
	}

	if err := commit(); err != nil {
		log.Error(r.Context(), "oauth callback: failed to commit transaction", "error", err)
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
