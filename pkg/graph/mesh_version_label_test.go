package graph

import (
	"context"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/optional"
)

func labelTestLatest(t *testing.T, r *Resolver, txDB *tx.DB, meshID configuration.MeshID) *configuration.MeshVersion {
	t.Helper()
	latest, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.MeshVersion, error) {
		return r.meshVersionQueries.GetLatestMeshVersion(ctx, meshID)
	})
	if err != nil {
		t.Fatalf("GetLatestMeshVersion: %v", err)
	}
	return latest
}

// labelTestNewVersion saves a new version of the mesh, with the model set of
// its latest one.
func labelTestNewVersion(t *testing.T, r *Resolver, txDB *tx.DB, meshID configuration.MeshID) *configuration.MeshVersion {
	t.Helper()
	latest := labelTestLatest(t, r, txDB, meshID)
	version, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.MeshVersion, error) {
		return r.meshVersionQueries.CreateMeshVersion(ctx, meshID, latest.ModelSetID)
	})
	if err != nil {
		t.Fatalf("CreateMeshVersion: %v", err)
	}
	return version
}

func labelTestLabel(t *testing.T, r *Resolver, txDB *tx.DB, id configuration.MeshVersionID, label string) *configuration.MeshVersion {
	t.Helper()
	version, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.MeshVersion, error) {
		return (&mutationResolver{r}).LabelMeshVersion(ctx, id, label, true)
	})
	if err != nil {
		t.Fatalf("LabelMeshVersion: %v", err)
	}
	return version
}

func labelTestUnlabel(r *Resolver, txDB *tx.DB, id configuration.MeshVersionID) (*configuration.MeshVersion, error) {
	return tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.MeshVersion, error) {
		return (&mutationResolver{r}).UnlabelMeshVersion(ctx, id)
	})
}

func labelTestGet(t *testing.T, r *Resolver, txDB *tx.DB, id configuration.MeshVersionID) *configuration.MeshVersion {
	t.Helper()
	version, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.MeshVersion, error) {
		return r.meshVersionQueries.GetMeshVersion(ctx, id)
	})
	if err != nil {
		t.Fatalf("GetMeshVersion: %v", err)
	}
	return version
}

func TestUnlabelMeshVersionRemovesTheLabel(t *testing.T) {
	r, txDB := routeTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "unlabel")
	v := labelTestLabel(t, r, txDB, labelTestLatest(t, r, txDB, meshID).ID, "a-baseline")

	got, err := labelTestUnlabel(r, txDB, v.ID)
	if err != nil {
		t.Fatalf("UnlabelMeshVersion: %v", err)
	}
	if got.Label.HasValue() || got.ID != v.ID || got.Ordinal != v.Ordinal {
		t.Fatalf("returned = %+v, want unlabelled version %d (ordinal %d)", got, v.ID, v.Ordinal)
	}

	stored := labelTestGet(t, r, txDB, v.ID)
	if stored.Label.HasValue() {
		t.Fatalf("stored = %+v, want unlabelled", stored)
	}
}

func TestUnlabelMeshVersionWithoutALabelChangesNothing(t *testing.T) {
	r, txDB := routeTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "unlabel-twice")
	v := labelTestLabel(t, r, txDB, labelTestLatest(t, r, txDB, meshID).ID, "a")

	var first *configuration.MeshVersion
	for i := 0; i < 2; i++ {
		got, err := labelTestUnlabel(r, txDB, v.ID)
		if err != nil {
			t.Fatalf("UnlabelMeshVersion call %d: %v", i+1, err)
		}
		if got.Label.HasValue() {
			t.Fatalf("call %d: label = %v, want none", i+1, got.Label)
		}
		if first == nil {
			first = got
		} else if !got.UpdatedAt.Equal(first.UpdatedAt) {
			t.Fatalf("call %d: updated_at = %v, want %v from call 1", i+1, got.UpdatedAt, first.UpdatedAt)
		}
	}
}

func TestARemovedLabelCanGoOnAnotherVersion(t *testing.T) {
	r, txDB := routeTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "unlabel-reuse")
	v1 := labelTestLabel(t, r, txDB, labelTestLatest(t, r, txDB, meshID).ID, "a")
	if _, err := labelTestUnlabel(r, txDB, v1.ID); err != nil {
		t.Fatalf("UnlabelMeshVersion: %v", err)
	}

	v2 := labelTestLabel(t, r, txDB, labelTestNewVersion(t, r, txDB, meshID).ID, "a")

	byLabel, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.MeshVersion, error) {
		return r.meshVersionQueries.GetMeshVersionByLabel(ctx, meshID, "a")
	})
	if err != nil {
		t.Fatalf("GetMeshVersionByLabel: %v", err)
	}
	if byLabel.ID != v2.ID {
		t.Fatalf("label a is on version %d, want %d", byLabel.ID, v2.ID)
	}
}

func TestLabelMeshVersionWithOverrideMovesTheLabel(t *testing.T) {
	r, txDB := routeTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "label-override")
	v1 := labelTestLabel(t, r, txDB, labelTestLatest(t, r, txDB, meshID).ID, "prod")

	v2 := labelTestLabel(t, r, txDB, labelTestNewVersion(t, r, txDB, meshID).ID, "prod")
	if v2.Label != optional.Of("prod") {
		t.Fatalf("version %d has label %v, want prod", v2.ID, v2.Label)
	}
	if old := labelTestGet(t, r, txDB, v1.ID); old.Label.HasValue() {
		t.Fatalf("version %d still has label %v, want none", v1.ID, old.Label)
	}
}

func TestLabelMeshVersionWithoutOverrideRefusesALabelInUse(t *testing.T) {
	r, txDB := routeTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "label-no-override")
	v1 := labelTestLabel(t, r, txDB, labelTestLatest(t, r, txDB, meshID).ID, "prod")
	v2 := labelTestNewVersion(t, r, txDB, meshID)

	_, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.MeshVersion, error) {
		return (&mutationResolver{r}).LabelMeshVersion(ctx, v2.ID, "prod", false)
	})
	if err == nil {
		t.Fatal("labeling a second version prod without override succeeded, want an error")
	}
	if old := labelTestGet(t, r, txDB, v1.ID); old.Label != optional.Of("prod") {
		t.Fatalf("version %d has label %v, want prod", v1.ID, old.Label)
	}
}

func TestUnlabelMeshVersionOfAMissingVersionIsNotFound(t *testing.T) {
	r, txDB := routeTestResolver(t)

	_, err := labelTestUnlabel(r, txDB, common.EntityID[configuration.MeshVersion](999999))
	if err == nil {
		t.Fatal("UnlabelMeshVersion of a missing version returned no error")
	}
	ce, ok := errors.AsT[errors.CategorizedError](err)
	if !ok || ce.ErrorCategory() != errors.ErrorCategoryNotFound {
		t.Fatalf("err = %v, want a not-found error", err)
	}
}

func labelTestVersionByLabel(t *testing.T, r *Resolver, txDB *tx.DB, meshID configuration.MeshID, label string) *configuration.MeshVersion {
	t.Helper()
	version, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.MeshVersion, error) {
		mesh, err := r.meshQueries.GetMesh(ctx, meshID)
		if err != nil {
			return nil, err
		}
		return (&meshResolver{r}).VersionByLabel(ctx, mesh, label)
	})
	if err != nil {
		t.Fatalf("VersionByLabel(%q): %v", label, err)
	}
	return version
}

func TestVersionByLabelFindsTheLabeledVersion(t *testing.T) {
	r, txDB := routeTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "version-by-label")
	v := labelTestLabel(t, r, txDB, labelTestLatest(t, r, txDB, meshID).ID, "a-baseline")

	got := labelTestVersionByLabel(t, r, txDB, meshID, "a-baseline")
	if got == nil || got.ID != v.ID {
		t.Fatalf("VersionByLabel = %+v, want version %d", got, v.ID)
	}
}

func TestVersionByLabelIsNullForAnUnknownLabel(t *testing.T) {
	r, txDB := routeTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "version-by-label-missing")

	if got := labelTestVersionByLabel(t, r, txDB, meshID, "missing"); got != nil {
		t.Fatalf("VersionByLabel = %+v, want nil", got)
	}
}

// Labeling a version names it and nothing else: the latest version stays the
// latest, and no version is made.
func TestLabelMeshVersionMakesNoVersion(t *testing.T) {
	r, txDB := routeTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "label-latest")
	latest := labelTestLatest(t, r, txDB, meshID)

	labeled := labelTestLabel(t, r, txDB, latest.ID, "a")
	if labeled.ID != latest.ID || !labeled.IsLatest || labeled.Label != optional.Of("a") {
		t.Fatalf("labeled = %+v, want version %d, still the latest, labeled a", labeled, latest.ID)
	}
	if after := labelTestLatest(t, r, txDB, meshID); after.ID != latest.ID {
		t.Fatalf("the latest version is %d after labeling, want %d", after.ID, latest.ID)
	}
}

func TestLabelMeshVersionOfAMissingVersionIsNotFound(t *testing.T) {
	r, txDB := routeTestResolver(t)

	_, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.MeshVersion, error) {
		return (&mutationResolver{r}).LabelMeshVersion(ctx, common.EntityID[configuration.MeshVersion](999999), "a", true)
	})
	ce, ok := errors.AsT[errors.CategorizedError](err)
	if !ok || ce.ErrorCategory() != errors.ErrorCategoryNotFound {
		t.Fatalf("err = %v, want a not-found error", err)
	}
}
