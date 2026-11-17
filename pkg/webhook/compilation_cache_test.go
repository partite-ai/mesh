package webhook

import (
	"context"
	"io/fs"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/tetratelabs/wazero"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
)

// A runtime given a compilation cache in a directory leaves the code it
// compiled there, and a runtime started later on the same directory runs
// handlers with it.
func TestCompiledCodeIsKeptInTheCacheDirectory(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	code := []byte(`export function handle() {}`)

	for run := range 2 {
		cache, err := wazero.NewCompilationCacheWithDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		rt, err := NewRuntime(ctx, RuntimeOptions{CallTimeout: 30 * time.Second, MemoryLimitMB: 64, CompilationCache: cache})
		if err != nil {
			t.Fatal(err)
		}
		rh := rt.NewRequestHandler(&HandlerCode{
			Type:       configuration.WebhookHandlerTypeJavaScript,
			OpenCode:   codeOpener(code),
			CodeSHA256: codeSHA256(code),
		}, NewMemoryBudget(1024))
		if rec, _ := serve(t, rh, `{}`, http.Header{}); rec.Code != http.StatusOK {
			t.Fatalf("run %d: status = %d, body %q", run, rec.Code, rec.Body.String())
		}
		rt.Close(ctx)
		if err := cache.Close(ctx); err != nil {
			t.Fatal(err)
		}

		files := 0
		err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err == nil && entry.Type().IsRegular() {
				files++
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if files == 0 {
			t.Fatalf("run %d: the cache directory holds no compiled code", run)
		}
	}
}
