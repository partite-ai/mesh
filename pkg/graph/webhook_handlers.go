package graph

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"strings"

	"github.com/99designs/gqlgen/graphql"
	"github.com/partite-ai/mesh/pkg/blob"
	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/webhook"
	"github.com/partite-ai/optional"
)

func webhookHandlerTypeFromGraphQL(handlerType model.WebhookHandlerType) (configuration.WebhookHandlerType, error) {
	switch handlerType {
	case model.WebhookHandlerTypeJavascript:
		return configuration.WebhookHandlerTypeJavaScript, nil
	case model.WebhookHandlerTypeWasmComponent:
		return configuration.WebhookHandlerTypeWasmComponent, nil
	default:
		return "", fmt.Errorf("unsupported webhook handler type: %s", handlerType)
	}
}

func webhookHandlerTypeToGraphQL(handlerType configuration.WebhookHandlerType) (model.WebhookHandlerType, error) {
	switch handlerType {
	case configuration.WebhookHandlerTypeJavaScript:
		return model.WebhookHandlerTypeJavascript, nil
	case configuration.WebhookHandlerTypeWasmComponent:
		return model.WebhookHandlerTypeWasmComponent, nil
	default:
		return "", fmt.Errorf("unknown webhook handler type: %s", handlerType)
	}
}

// webhookHandlerValuesFromGraphQL converts a JSON input of the handler, its
// config or its secrets, to a map of strings. A nil input gives an empty map.
func webhookHandlerValuesFromGraphQL(field string, values any) (map[string]string, error) {
	if values == nil {
		return map[string]string{}, nil
	}
	inValues, ok := values.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("webhook handler %s must be a map of string to string", field)
	}
	handlerValues := make(map[string]string, len(inValues))
	for k, v := range inValues {
		strVal, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("webhook handler %s values must be strings", field)
		}
		handlerValues[k] = strVal
	}
	return handlerValues, nil
}

// webhookHandlerSecretChanges reads the secrets of a handler update, a map of
// name to string or null: a string sets that secret, and null deletes it.
func webhookHandlerSecretChanges(values any) (set map[string]string, deleted []string, err error) {
	changes, ok := values.(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("webhook handler secrets must be a map of string to string or null")
	}
	set = make(map[string]string, len(changes))
	for name, value := range changes {
		switch value := value.(type) {
		case string:
			set[name] = value
		case nil:
			deleted = append(deleted, name)
		default:
			return nil, nil, fmt.Errorf("webhook handler secret values must be strings or null")
		}
	}
	return set, deleted, nil
}

// changeWebhookHandlerSecrets sets and deletes secrets of a destination's
// handler by name, and keeps the others.
func (r *Resolver) changeWebhookHandlerSecrets(ctx context.Context, destinationID configuration.WebhookDestinationID, set map[string]string, deleted []string) error {
	secrets, err := webhook.ReadSecrets(ctx, r.credentials, destinationID.ExternalRepresentation())
	if err != nil {
		return fmt.Errorf("failed to read the webhook handler's secrets: %w", err)
	}
	for _, name := range deleted {
		delete(secrets, name)
	}
	maps.Copy(secrets, set)
	return r.storeWebhookHandlerSecrets(ctx, destinationID, secrets)
}

// storeWebhookHandlerSecrets replaces the secrets of a destination's handler.
func (r *Resolver) storeWebhookHandlerSecrets(ctx context.Context, destinationID configuration.WebhookDestinationID, secrets map[string]string) error {
	key := webhook.SecretsCredentialKey(destinationID.ExternalRepresentation())
	if err := r.credentials.Delete(ctx, key); err != nil {
		return err
	}
	if len(secrets) == 0 {
		return nil
	}
	stored := make(map[credential.SecretRole][]byte, len(secrets))
	for name, value := range secrets {
		if name == "" {
			return fmt.Errorf("webhook handler secret names must not be empty")
		}
		stored[credential.SecretRole(webhook.SecretRolePrefix+name)] = []byte(value)
	}
	err := r.credentials.Put(ctx, key, &credential.Credential{Method: webhook.SecretsCredentialMethod, Secrets: stored})
	if err != nil {
		return fmt.Errorf("failed to store the webhook handler's secrets: %w", err)
	}
	return nil
}

// checkedWebhookHandlerCode is handler code checked to run as its type, and
// its SHA-256 as lowercase hex.
type checkedWebhookHandlerCode struct {
	handlerType configuration.WebhookHandlerType
	source      webhookHandlerCodeSource
	sha256      string
}

// webhookHandlerCodeSource is the code a handler input gives: in the
// request, as an upload's id, or as a script's text. At most one is set.
type webhookHandlerCodeSource struct {
	upload   *graphql.Upload
	uploadID *string
	script   *string
}

// checkWebhookHandlerCode reads handler code and checks that it runs as
// handlerType, which compiles it. It reads no stored record, so it runs with
// no transaction open.
func (r *Resolver) checkWebhookHandlerCode(ctx context.Context, handlerType configuration.WebhookHandlerType, source webhookHandlerCodeSource) (*checkedWebhookHandlerCode, error) {
	given := 0
	for _, set := range []bool{source.upload != nil, source.uploadID != nil, source.script != nil} {
		if set {
			given++
		}
	}
	if given != 1 {
		return nil, fmt.Errorf("give the handler's code as exactly one of code, codeUpload and script")
	}
	maxSize := webhook.MaxCodeSizeBytes(handlerType)
	var code io.Reader
	var size int64
	switch {
	case source.upload != nil:
		code, size = source.upload.File, source.upload.Size
	case source.uploadID != nil:
		content, contentSize, err := r.blobs.PendingBlob(*source.uploadID).Open(ctx)
		if err != nil {
			return nil, webhookUploadError(ctx, *source.uploadID, maxSize, err)
		}
		defer content.Close()
		code, size = content, contentSize
	default:
		if handlerType != configuration.WebhookHandlerTypeJavaScript {
			return nil, fmt.Errorf("a script is code for a JAVASCRIPT handler only")
		}
		if len(*source.script) > maxContentFieldSize {
			return nil, fmt.Errorf("the script is larger than %d KiB; give it as codeUpload", maxContentFieldSize>>10)
		}
		code, size = strings.NewReader(*source.script), int64(len(*source.script))
	}
	if size > int64(maxSize) {
		return nil, fmt.Errorf("webhook handler code size exceeds maximum allowed size of %d bytes", maxSize)
	}
	hash := sha256.New()
	if err := r.webhookRuntime.ValidateHandlerCode(ctx, handlerType, io.TeeReader(code, hash)); err != nil {
		return nil, fmt.Errorf("invalid webhook handler code: %w", err)
	}
	return &checkedWebhookHandlerCode{handlerType: handlerType, source: source, sha256: hex.EncodeToString(hash.Sum(nil))}, nil
}

// webhookUploadError says what is wrong with the upload of handler code
// uploadID names, for a handler that takes at most maxSize bytes.
func webhookUploadError(ctx context.Context, uploadID string, maxSize int, err error) error {
	switch {
	case errors.Is(err, blob.ErrNotFound):
		return fmt.Errorf("there is no upload %q, or it has expired", uploadID)
	case errors.Is(err, blob.ErrTooLarge):
		return fmt.Errorf("webhook handler code size exceeds maximum allowed size of %d bytes", maxSize)
	}
	log.Error(ctx, "failed to read webhook handler code", "error", err)
	return fmt.Errorf("failed to read webhook handler code: %w", err)
}

// createWebhookHandlerArtifact stores checked handler code for a handler of
// handlerType.
func (r *Resolver) createWebhookHandlerArtifact(ctx context.Context, handlerType configuration.WebhookHandlerType, code *checkedWebhookHandlerCode) (configuration.WebhookHandlerArtifactID, error) {
	var zeroID configuration.WebhookHandlerArtifactID
	if code == nil {
		return zeroID, errors.New("webhook handler code was not checked")
	}
	if code.handlerType != handlerType {
		return zeroID, fmt.Errorf("webhook handler code was checked as %s, and the handler is %s", code.handlerType, handlerType)
	}
	var blobID configuration.BlobID
	if code.source.uploadID != nil {
		uploadID := *code.source.uploadID
		maxSize := webhook.MaxCodeSizeBytes(handlerType)
		claimed, digest, err := r.blobs.Claim(ctx, uploadID, int64(maxSize))
		if err != nil {
			return zeroID, webhookUploadError(ctx, uploadID, maxSize, err)
		}
		// The upload URL takes a PUT until it expires, so the content may
		// have changed since it was checked.
		if digest != code.sha256 {
			return zeroID, fmt.Errorf("the upload %q changed after it was checked; upload the code again", uploadID)
		}
		blobID = claimed
	} else {
		var content io.Reader
		var size int64
		if code.source.upload != nil {
			file := code.source.upload.File
			if _, err := file.Seek(0, io.SeekStart); err != nil {
				return zeroID, err
			}
			content, size = file, code.source.upload.Size
		} else {
			content, size = strings.NewReader(*code.source.script), int64(len(*code.source.script))
		}
		var err error
		blobID, err = r.blobs.Put(ctx, content, size)
		if err != nil {
			log.Error(ctx, "failed to store webhook handler code", "error", err)
			return zeroID, err
		}
	}
	artifact, err := r.webhookHandlerArtifactQueries.CreateWebhookHandlerArtifact(ctx, &configuration.WebhookHandlerArtifactCreateParams{
		BlobID:         blobID,
		ArtifactSHA256: code.sha256,
	})
	if err != nil {
		log.Error(ctx, "failed to store webhook handler code", "error", err)
		return zeroID, err
	}
	return artifact.ID, nil
}

// deleteWebhookDestination deletes a destination and its handler's code.
// Deleting the destination deletes its handler row, but not the handler's
// artifact, so the artifact is deleted here. The caller deletes the
// destination's secrets, after this has deleted the rows.
func (r *Resolver) deleteWebhookDestination(ctx context.Context, destinationID configuration.WebhookDestinationID) error {
	handler, err := r.webhookHandlerQueries.FindWebhookHandlerByDestinationID(ctx, destinationID)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		handler = nil
	}
	if err := r.webhookDestinationQueries.DeleteWebhookDestination(ctx, destinationID); err != nil {
		return err
	}
	if handler == nil {
		return nil
	}
	return r.webhookHandlerArtifactQueries.DeleteWebhookHandlerArtifact(ctx, handler.ArtifactID)
}

func (r *Resolver) createWebhookHandler(ctx context.Context, destinationID configuration.WebhookDestinationID, input *model.WebhookHandlerCreateInput, code *checkedWebhookHandlerCode) error {
	handlerType, err := webhookHandlerTypeFromGraphQL(input.Type)
	if err != nil {
		return err
	}
	handlerConfig, err := webhookHandlerValuesFromGraphQL("config", input.Config.Value())
	if err != nil {
		return err
	}
	secrets, err := webhookHandlerValuesFromGraphQL("secrets", input.Secrets.Value())
	if err != nil {
		return err
	}
	artifactID, err := r.createWebhookHandlerArtifact(ctx, handlerType, code)
	if err != nil {
		return err
	}
	err = r.webhookHandlerQueries.CreateWebhookHandler(ctx, &configuration.WebhookHandlerCreateParams{
		WebhookDestinationID: destinationID,
		Type:                 handlerType,
		ArtifactID:           artifactID,
		Config:               handlerConfig,
	})
	if err != nil {
		log.Error(ctx, "failed to create webhook handler", "webhookDestinationID", destinationID, "error", err)
		return err
	}
	return r.storeWebhookHandlerSecrets(ctx, destinationID, secrets)
}

// updateWebhookHandler applies input to the destination's handler, with the
// code it supplies already checked. A nil input removes the handler.
func (r *Resolver) updateWebhookHandler(ctx context.Context, destinationID configuration.WebhookDestinationID, input *model.WebhookHandlerUpdateInput, code *checkedWebhookHandlerCode) error {
	oldHandler, err := r.webhookHandlerQueries.FindWebhookHandlerByDestinationID(ctx, destinationID)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			log.Error(ctx, "failed to get existing webhook handler", "webhookDestinationID", destinationID, "error", err)
			return err
		}
		oldHandler = nil
	}

	if input == nil {
		if oldHandler == nil {
			return nil
		}
		if err := r.webhookHandlerQueries.DeleteWebhookHandlerByDestinationID(ctx, destinationID); err != nil {
			log.Error(ctx, "failed to delete webhook handler", "webhookDestinationID", destinationID, "error", err)
			return err
		}
		if err := r.storeWebhookHandlerSecrets(ctx, destinationID, nil); err != nil {
			return err
		}
		return r.webhookHandlerArtifactQueries.DeleteWebhookHandlerArtifact(ctx, oldHandler.ArtifactID)
	}

	if oldHandler == nil {
		if !input.Type.IsSet() || input.Type.Value() == nil {
			return fmt.Errorf("webhook handler type is required when creating a new handler")
		}
		if code == nil {
			return fmt.Errorf("webhook handler code is required when creating a new handler")
		}
		// A new handler has no secrets to keep or delete, so a name set to
		// null is left out.
		secrets := input.Secrets
		if changes, ok := input.Secrets.Value().(map[string]any); ok {
			set := make(map[string]any, len(changes))
			for name, value := range changes {
				if value != nil {
					set[name] = value
				}
			}
			secrets = graphql.OmittableOf[any](set)
		}
		return r.createWebhookHandler(ctx, destinationID, &model.WebhookHandlerCreateInput{
			Type:    *input.Type.Value(),
			Config:  input.Config,
			Secrets: secrets,
		}, code)
	}

	handlerType := oldHandler.Type
	if input.Type.IsSet() {
		if input.Type.Value() == nil {
			return fmt.Errorf("webhook handler type cannot be null")
		}
		handlerType, err = webhookHandlerTypeFromGraphQL(*input.Type.Value())
		if err != nil {
			return err
		}
	}
	if (input.Code.Value() != nil || input.CodeUpload.Value() != nil || input.Script.Value() != nil) && code == nil {
		// The handler appeared after the update was prepared, so its code was
		// not checked against it.
		return fmt.Errorf("the webhook handler changed while it was being updated; try again")
	}
	if handlerType != oldHandler.Type && code == nil {
		return fmt.Errorf("webhook handler code is required when the handler type changes")
	}

	var handlerConfig optional.Optional[map[string]string]
	if input.Config.IsSet() {
		c, err := webhookHandlerValuesFromGraphQL("config", input.Config.Value())
		if err != nil {
			return err
		}
		handlerConfig = optional.Of(c)
	}
	var setSecrets map[string]string
	var deletedSecrets []string
	if input.Secrets.Value() != nil {
		setSecrets, deletedSecrets, err = webhookHandlerSecretChanges(input.Secrets.Value())
		if err != nil {
			return err
		}
	}

	var artifactID optional.Optional[configuration.WebhookHandlerArtifactID]
	if code != nil {
		id, err := r.createWebhookHandlerArtifact(ctx, handlerType, code)
		if err != nil {
			return err
		}
		artifactID = optional.Of(id)
	}

	err = r.webhookHandlerQueries.UpdateWebhookHandlerByDestinationID(ctx, destinationID, &configuration.WebhookHandlerUpdateParams{
		Type:       optional.Of(handlerType),
		ArtifactID: artifactID,
		Config:     handlerConfig,
	})
	if err != nil {
		log.Error(ctx, "failed to update webhook handler", "webhookDestinationID", destinationID, "error", err)
		return err
	}
	switch {
	case input.Secrets.IsSet() && input.Secrets.Value() == nil:
		if err := r.storeWebhookHandlerSecrets(ctx, destinationID, nil); err != nil {
			return err
		}
	case input.Secrets.IsSet():
		if err := r.changeWebhookHandlerSecrets(ctx, destinationID, setSecrets, deletedSecrets); err != nil {
			return err
		}
	}

	if artifactID.HasValue() {
		return r.webhookHandlerArtifactQueries.DeleteWebhookHandlerArtifact(ctx, oldHandler.ArtifactID)
	}
	return nil
}

// createWebhookDestinationPrepared is the handler code a new destination is
// given, checked before the write, or nil when it is given no handler.
type createWebhookDestinationPrepared struct {
	handlerCode *checkedWebhookHandlerCode
}

func (r *mutationResolver) prepareCreateWebhookDestination(ctx context.Context, input model.NewWebhookDestination) (createWebhookDestinationPrepared, error) {
	handler := input.Handler.Value()
	if handler == nil {
		return createWebhookDestinationPrepared{}, nil
	}
	handlerType, err := webhookHandlerTypeFromGraphQL(handler.Type)
	if err != nil {
		return createWebhookDestinationPrepared{}, err
	}
	code, err := r.checkWebhookHandlerCode(ctx, handlerType, webhookHandlerCodeSource{
		upload:   handler.Code.Value(),
		uploadID: handler.CodeUpload.Value(),
		script:   handler.Script.Value(),
	})
	if err != nil {
		return createWebhookDestinationPrepared{}, err
	}
	return createWebhookDestinationPrepared{handlerCode: code}, nil
}

// updateWebhookDestinationPrepared is the handler code an update supplies,
// checked before the write, or nil when it supplies none.
type updateWebhookDestinationPrepared struct {
	handlerCode *checkedWebhookHandlerCode
}

// prepareUpdateWebhookDestination checks the code an update supplies against
// the type the handler will have: the one the update gives, else the stored
// handler's.
func (r *mutationResolver) prepareUpdateWebhookDestination(ctx context.Context, id common.EntityID[configuration.WebhookDestination], input model.UpdateWebhookDestination) (updateWebhookDestinationPrepared, error) {
	handler := input.Handler.Value()
	if handler == nil || (handler.Code.Value() == nil && handler.CodeUpload.Value() == nil && handler.Script.Value() == nil) {
		return updateWebhookDestinationPrepared{}, nil
	}
	var handlerType configuration.WebhookHandlerType
	if given := handler.Type.Value(); given != nil {
		t, err := webhookHandlerTypeFromGraphQL(*given)
		if err != nil {
			return updateWebhookDestinationPrepared{}, err
		}
		handlerType = t
	} else {
		stored, err := tx.DoTx(ctx, r.db, readTransaction, func(ctx context.Context) (*configuration.WebhookHandler, error) {
			return r.webhookHandlerQueries.FindWebhookHandlerByDestinationID(ctx, id)
		})
		if errors.Is(err, sql.ErrNoRows) {
			// There is no handler to take the type from, which the write
			// reports.
			return updateWebhookDestinationPrepared{}, nil
		}
		if err != nil {
			return updateWebhookDestinationPrepared{}, err
		}
		handlerType = stored.Type
	}
	code, err := r.checkWebhookHandlerCode(ctx, handlerType, webhookHandlerCodeSource{
		upload:   handler.Code.Value(),
		uploadID: handler.CodeUpload.Value(),
		script:   handler.Script.Value(),
	})
	if err != nil {
		return updateWebhookDestinationPrepared{}, err
	}
	return updateWebhookDestinationPrepared{handlerCode: code}, nil
}
