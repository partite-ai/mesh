package credential_test

import (
	"net/http"
	"testing"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/credential/credentialtest"
)

func TestMemoryStore(t *testing.T) {
	credentialtest.Run(t, func(t *testing.T, httpClient *http.Client) credential.Service {
		return credential.NewStoreService(credential.NewMemoryStore(), httpClient)
	})
}
