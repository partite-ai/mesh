package runtime

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/memory"

	"github.com/partite-ai/mesh/pkg/remotestore"
	_ "github.com/partite-ai/mesh/pkg/runtime/model/all"
	"github.com/partite-ai/mesh/pkg/runtime/model/openai"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// The ids the cloud returns in the responses below. A mesh keeps them as the
// text it was given, because only the cloud that made them can read them as
// rows, so these need no shape of any kind.
const (
	storeOneID = memory.StoreID("mst_one")
	storeTwoID = memory.StoreID("mst_two")
	meshID     = "msh_one"
	embedderID = "emb_one"
	modelID    = "mdl_one"
)

// storeInfo is the store the cloud returns for storeOneID, with one scope of
// each kind under it.
func storeInfo() *remotestore.MemoryStoreInfo {
	return &remotestore.MemoryStoreInfo{
		MemoryStoreID:             string(storeOneID),
		Name:                      "support",
		IngestConversations:       true,
		IndexConversationMessages: true,
		EmbeddingProfileID:        string(embedderID),
		UserNameTagKey:            "user_name",
		Scopes: []*remotestore.MemoryScopeInfo{
			{
				Description:              "what one customer said",
				Kind:                     "sliced",
				Key:                      "customer",
				Match:                    "customer",
				ExtractionEnabled:        true,
				ExtractionPrompt:         "take the orders",
				ExtractionModelProfileID: string(modelID),
			},
			{
				Kind:                        "unsliced",
				Key:                         "topic",
				Value:                       "product",
				Match:                       "topic:",
				ConsolidationEnabled:        true,
				ConsolidationPrompt:         "fold them",
				ConsolidationModelProfileID: string(modelID),
			},
		},
	}
}

// cloud serves the configuration of memory the way the control plane does, and
// records the paths it was asked for.
func cloud(t *testing.T) (*MemoryConfiguration, *[]string) {
	t.Helper()
	var asked []string

	mux := http.NewServeMux()
	write := func(w http.ResponseWriter, data any) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(data); err != nil {
			t.Errorf("encode the response: %v", err)
		}
	}
	mux.HandleFunc("GET /remotestore/configuration/memory_stores", func(w http.ResponseWriter, r *http.Request) {
		write(w, remotestore.MemoryStoresInfo{Stores: []*remotestore.MemoryStoreInfo{
			storeInfo(),
			{MemoryStoreID: string(storeTwoID), Name: "notes"},
		}})
	})
	mux.HandleFunc("GET /remotestore/configuration/memory_stores/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != string(storeOneID) {
			http.Error(w, "no such store", http.StatusNotFound)
			return
		}
		write(w, storeInfo())
	})
	mux.HandleFunc("GET /remotestore/configuration/meshes/{id}", func(w http.ResponseWriter, r *http.Request) {
		info := remotestore.MeshInfo{MeshID: r.PathValue("id"), Name: "the support mesh"}
		if r.PathValue("id") == string(meshID) {
			info.MemoryStore = storeInfo()
		}
		write(w, info)
	})
	mux.HandleFunc("GET /remotestore/configuration/embedding_profiles/{id}", func(w http.ResponseWriter, r *http.Request) {
		write(w, remotestore.EmbeddingProfileInfo{
			EmbeddingProfileID: r.PathValue("id"),
			Name:               "small",
			ProviderType:       "openai",
			ProviderID:         "mp_openai",
			ProviderConfig:     json.RawMessage(`{}`),
			ProfileConfig:      json.RawMessage(`{"model":"text-embedding-3-small","dimensions":1536}`),
			Dimensions:         1536,
		})
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer prt_ak_KID_secret" {
			http.Error(w, "no credentials", http.StatusUnauthorized)
			return
		}
		asked = append(asked, r.URL.Path)
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	base, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse the server url: %v", err)
	}
	// The provider's key, as the credential service reads it from the cloud.
	credentials := credential.NewStoreService(credential.NewMemoryStore(), nil)
	if err := credentials.Put(t.Context(), provider.CredentialKey("mp_openai"), &credential.Credential{
		Method:  provider.CredentialMethod,
		Secrets: map[credential.SecretRole][]byte{openai.APIKeySecret: []byte("sk-test")},
	}); err != nil {
		t.Fatal(err)
	}
	return NewMemoryConfiguration(base.JoinPath("/remotestore/configuration/"), "prt_ak_KID_secret", nil, credentials), &asked
}

// A mesh configured from the cloud reads one store over HTTP, and reads it as
// the configuration database would state it.
func TestAStoreIsReadFromTheCloud(t *testing.T) {
	c, asked := cloud(t)

	store, err := c.Store(t.Context(), storeOneID)
	if err != nil {
		t.Fatalf("Store() = %v", err)
	}
	if store.ID != storeOneID {
		t.Errorf("the store is %s, want %s", store.ID, string(storeOneID))
	}
	if store.Name != "support" {
		t.Errorf("the store is called %q, want %q", store.Name, "support")
	}
	if !store.IngestConversations || !store.IndexConversationMessages {
		t.Errorf("the store ingests %v and indexes %v, want both set",
			store.IngestConversations, store.IndexConversationMessages)
	}
	if store.EmbeddingProfileID == "" || store.EmbeddingProfileID != embedderID {
		t.Errorf("the store embeds with %v, want %s", store.EmbeddingProfileID, string(embedderID))
	}
	if store.UserNameTagKey != "user_name" {
		t.Errorf("the store reads the name from %q, want %q", store.UserNameTagKey, "user_name")
	}
	if len(*asked) != 1 || (*asked)[0] != "/remotestore/configuration/memory_stores/"+string(storeOneID) {
		t.Errorf("the client asked for %v, want the store alone", *asked)
	}
}

// A store the cloud returns with no embedding profile and no tag key has
// neither, rather than an empty one.
func TestAStoreWithNoProfileHoldsNone(t *testing.T) {
	c, _ := cloud(t)

	stores, err := c.Stores(t.Context())
	if err != nil {
		t.Fatalf("Stores() = %v", err)
	}
	if len(stores) != 2 {
		t.Fatalf("the cloud stated %d stores, want 2", len(stores))
	}
	if stores[1].EmbeddingProfileID != "" {
		t.Errorf("the second store embeds with %v, want nothing", stores[1].EmbeddingProfileID)
	}
	if stores[1].UserNameTagKey != "" {
		t.Errorf("the second store reads a name from %v, want nothing", stores[1].UserNameTagKey)
	}
}

// The store of one mesh is read with the mesh, and the sync of it runs against
// what the cloud stated.
func TestTheStoreOfAMeshIsReadFromTheCloud(t *testing.T) {
	c, _ := cloud(t)

	store, err := c.StoreForMesh(t.Context(), meshID)
	if err != nil {
		t.Fatalf("StoreForMesh() = %v", err)
	}
	if store == nil || store.ID != storeOneID {
		t.Fatalf("the mesh holds %v, want the one store", store)
	}
}

// A mesh that has no memory is not an error: it is a mesh whose agents read
// and write nothing.
func TestAMeshWithNoStoreHoldsNone(t *testing.T) {
	c, _ := cloud(t)

	store, err := c.StoreForMesh(t.Context(), "msh_none")
	if err != nil {
		t.Fatalf("StoreForMesh() = %v", err)
	}
	if store != nil {
		t.Errorf("the mesh holds %v, want no store", store)
	}
}

// Each scope comes back with the tag it applies, the layers it runs and the
// model profiles those layers run on, because the sync writes all of them into
// the memory engine.
func TestTheScopesOfAStoreAreReadFromTheCloud(t *testing.T) {
	c, _ := cloud(t)

	scopes, err := c.Scopes(t.Context(), storeOneID)
	if err != nil {
		t.Fatalf("Scopes() = %v", err)
	}
	if len(scopes) != 2 {
		t.Fatalf("the store holds %d scopes, want 2", len(scopes))
	}

	sliced := scopes[0]
	if sliced.StoreID != storeOneID {
		t.Errorf("the scope is under store %s, want %s",
			sliced.StoreID, string(storeOneID))
	}
	if sliced.Kind != memory.ScopeKindSliced {
		t.Errorf("the first scope is %v, want a sliced scope", sliced.Kind)
	}
	if sliced.Key != "customer" {
		t.Errorf("the first scope claims %q, want %q", sliced.Key, "customer")
	}
	if !sliced.ExtractionEnabled || sliced.ExtractionPrompt != "take the orders" {
		t.Errorf("the first scope extracts %v with %q, want it on with the prompt",
			sliced.ExtractionEnabled, sliced.ExtractionPrompt)
	}
	if sliced.ExtractionModelProfileID == "" || sliced.ExtractionModelProfileID != modelID {
		t.Errorf("the first scope extracts on %v, want %s",
			sliced.ExtractionModelProfileID, string(modelID))
	}

	unsliced := scopes[1]
	if unsliced.Kind != memory.ScopeKindUnsliced {
		t.Errorf("the second scope is %v, want an unsliced scope", unsliced.Kind)
	}
	if unsliced.Value != "product" || unsliced.Match != "topic:" {
		t.Errorf("the second scope matches %q under %q, want the value and the prefix",
			unsliced.Match, unsliced.Value)
	}
	if !unsliced.ConsolidationEnabled || unsliced.ConsolidationModelProfileID == "" {
		t.Errorf("the second scope consolidates %v on %v, want it on with a profile",
			unsliced.ConsolidationEnabled, unsliced.ConsolidationModelProfileID)
	}
}

// The embedding profile of a store builds an embedder of the provider the cloud
// named, in the format the records of the store are already held in.
func TestTheEmbedderOfAStoreIsBuiltFromTheCloud(t *testing.T) {
	c, _ := cloud(t)

	embedder, err := c.Embedder(t.Context(), embedderID)
	if err != nil {
		t.Fatalf("Embedder() = %v", err)
	}
	format := embedder.Format()
	if format.Model != "text-embedding-3-small" || format.Dimensions != 1536 {
		t.Errorf("the embedder is %+v, want the model and the size the cloud stated", format)
	}
}

// A store the cloud does not hold is an error, not an empty store.
func TestAStoreTheCloudDoesNotHoldIsAnError(t *testing.T) {
	c, _ := cloud(t)

	if _, err := c.Store(t.Context(), storeTwoID); err == nil {
		t.Error("Store() of a store the cloud does not hold returned no error")
	}
}
