package model

import (
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
)

// WebhookHandlerCode is the GraphQL view of a webhook handler's code.
//
// It is written by hand rather than generated because it carries the artifact
// id and the handler type, which are not fields of the GraphQL type. The
// script resolver uses them to read the code only when it is asked for.
type WebhookHandlerCode struct {
	ArtifactID  configuration.WebhookHandlerArtifactID `json:"-"`
	BlobID      configuration.BlobID                   `json:"-"`
	HandlerType configuration.WebhookHandlerType       `json:"-"`
	Size        int                                    `json:"size"`
	SHA256      string                                 `json:"sha256"`
}
