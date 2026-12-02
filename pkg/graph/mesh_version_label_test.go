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

func labelTestDraft(t *testing.T, r *Resolver, txDB *tx.DB, meshID configuration.MeshID) *configuration.MeshVersion {
	t.Helper()
	draft, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.MeshVersion, error) {
		return r.meshVersionQueries.GetDraftMeshVersion(ctx, meshID)
	})
	if err != nil {
		t.Fatalf("GetDraftMeshVersion: %v", err)
	}
	return draft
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

func TestUnlabelMeshVersionRemovesTheLabelAndKeepsTheVersionFrozen(t *testing.T) {
	r, txDB := routeTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "unlabel-frozen")
	v := labelTestLabel(t, r, txDB, labelTestDraft(t, r, txDB, meshID).ID, "a-baseline")

	got, err := labelTestUnlabel(r, txDB, v.ID)
	if err != nil {
		t.Fatalf("UnlabelMeshVersion: %v", err)
	}
	if got.Label.HasValue() || got.ID != v.ID || got.Ordinal != v.Ordinal {
		t.Fatalf("returned = %+v, want unlabelled version %d (ordinal %d)", got, v.ID, v.Ordinal)
	}

	stored := labelTestGet(t, r, txDB, v.ID)
	if stored.IsDraft || stored.Label.HasValue() {
		t.Fatalf("stored = %+v, want frozen and unlabelled", stored)
	}
}

func TestUnlabelMeshVersionWithoutALabelChangesNothing(t *testing.T) {
	r, txDB := routeTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "unlabel-twice")
	v := labelTestLabel(t, r, txDB, labelTestDraft(t, r, txDB, meshID).ID, "a")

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
	v1 := labelTestLabel(t, r, txDB, labelTestDraft(t, r, txDB, meshID).ID, "a")
	if _, err := labelTestUnlabel(r, txDB, v1.ID); err != nil {
		t.Fatalf("UnlabelMeshVersion: %v", err)
	}

	v2 := labelTestLabel(t, r, txDB, labelTestDraft(t, r, txDB, meshID).ID, "a")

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
	v := labelTestLabel(t, r, txDB, labelTestDraft(t, r, txDB, meshID).ID, "a-baseline")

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

func labelTestLabelDraft(r *Resolver, txDB *tx.DB, meshID configuration.MeshID, label string) (*configuration.MeshVersion, error) {
	return tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.MeshVersion, error) {
		return (&mutationResolver{r}).LabelMeshDraft(ctx, meshID, label)
	})
}

func TestLabelMeshDraftFreezesTheCurrentDraftEachTime(t *testing.T) {
	r, txDB := routeTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "label-draft")
	draft := labelTestDraft(t, r, txDB, meshID)

	first, err := labelTestLabelDraft(r, txDB, meshID, "a")
	if err != nil {
		t.Fatalf("LabelMeshDraft(a): %v", err)
	}
	second, err := labelTestLabelDraft(r, txDB, meshID, "b")
	if err != nil {
		t.Fatalf("LabelMeshDraft(b): %v", err)
	}

	if first.ID != draft.ID || first.IsDraft || first.Label != optional.Of("a") {
		t.Fatalf("first = %+v, want frozen version %d labeled a", first, draft.ID)
	}
	if second.ID == first.ID || second.Ordinal != first.Ordinal+1 || second.IsDraft || second.Label != optional.Of("b") {
		t.Fatalf("second = %+v, want the next version (ordinal %d), frozen and labeled b", second, first.Ordinal+1)
	}
	if stored := labelTestGet(t, r, txDB, first.ID); stored.Label != optional.Of("a") {
		t.Fatalf("first version label = %v after the second call, want a", stored.Label)
	}
}

func TestLabelMeshDraftOfAMissingMeshIsNotFound(t *testing.T) {
	r, txDB := routeTestResolver(t)

	_, err := labelTestLabelDraft(r, txDB, common.EntityID[configuration.Mesh](999999), "a")
	ce, ok := errors.AsT[errors.CategorizedError](err)
	if !ok || ce.ErrorCategory() != errors.ErrorCategoryNotFound {
		t.Fatalf("err = %v, want a not-found error", err)
	}
}
