package resource

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// A resource appears in a value as {"$ref":"resource://r1"}, by its handle.
const ReferenceType = "resource"

// Reference returns the value a resource appears as, by its handle.
func Reference(handleID string) serializable.VReference {
	return serializable.NewReference(ReferenceType, handleID)
}

// ReadToolName and ReadToolScheme name the tool mesh offers for reading a
// resource: read_resource, at resource:read_resource.
const (
	ReadToolName   = "read_resource"
	ReadToolScheme = "resource"
)

// ErrContentNotFound is returned when the content of a resource was deleted.
var ErrContentNotFound = errors.New("resource content not found")

// A Handle names a resource in one conversation.
type Handle interface {
	// ID is how the history and the agent refer to the resource: r1, r2,
	// and on, in the order resources entered the conversation.
	ID() string
	Resource() Resource
}

// NewHandle returns the handle id names r by.
func NewHandle(id string, r Resource) Handle {
	return &handle{id: id, r: r}
}

type handle struct {
	id string
	r  Resource
}

func (h *handle) ID() string         { return h.id }
func (h *handle) Resource() Resource { return h.r }

// Find returns the handle with an id, if there is one.
func Find(handles []Handle, id string) (Handle, bool) {
	for _, h := range handles {
		if h.ID() == id {
			return h, true
		}
	}
	return nil, false
}

// FindAll returns the handles with the ids, in the order of handles. An id no
// handle has is left out.
func FindAll(handles []Handle, ids ...string) []Handle {
	var found []Handle
	for _, h := range handles {
		if slices.Contains(ids, h.ID()) {
			found = append(found, h)
		}
	}
	return found
}

// ArgumentMediaTypes returns the media types of the resources a tool can be
// handed by URI, each once: those that are Addressable and not only for the
// user.
func ArgumentMediaTypes(handles []Handle) []string {
	var mediaTypes []string
	for _, h := range handles {
		addressable, ok := h.Resource().(Addressable)
		if !ok || addressable.UserOnly() {
			continue
		}
		if mediaType := addressable.Summary().MediaType; !slices.Contains(mediaTypes, mediaType) {
			mediaTypes = append(mediaTypes, mediaType)
		}
	}
	return mediaTypes
}

type Kind string

const (
	KindFile       Kind = "file"        // a file a client attached
	KindToolMedia  Kind = "tool_media"  // an image or audio block a tool returned
	KindEmbedded   Kind = "embedded"    // a server resource that came with its content
	KindLink       Kind = "link"        // a server resource mesh knows only by URI
	KindReadResult Kind = "read_result" // what one read_resource call read
)

type Resource interface {
	Kind() Kind

	// Summary is what the model is told about the resource wherever it is
	// referred to.
	Summary() Summary

	// UserOnly reports whether the resource is only for the user. The model
	// never sees it.
	UserOnly() bool

	// ReferableByModel reports whether the model is shown the resource's
	// handle and may hand it on. A read result is not: the model sees its
	// content alone.
	ReferableByModel() bool
}

// A Summary is the facts about a resource an encoder renders. Each kind fills
// in the facts it has.
type Summary struct {
	Kind        Kind
	Name        string
	Description string
	MediaType   string
	Size        optional.Optional[int64]

	// ShowInFull is set when its text is rendered whole, never cut down by
	// the text cap.
	ShowInFull bool

	// AsOf is when the server last changed it, for an embedded resource.
	AsOf optional.Optional[time.Time]

	// Of, ReadAt, Offset and Limit describe a read result: the handle it
	// read, when, and which part.
	Of     string
	ReadAt time.Time
	Offset optional.Optional[int]
	Limit  optional.Optional[int]
}

// An Opener is a resource whose content mesh has, so it can be rendered or
// read without asking anyone.
type Opener interface {
	Resource
	Open(ctx context.Context) (io.ReadCloser, error)
}

// A Fetchable is a resource whose current content its MCP server can be asked
// for.
type Fetchable interface {
	Resource
	// ServerReadRequest is the resources/read to send for its current
	// content.
	ServerReadRequest() ServerReadRequest
}

// A ServerReadRequest is a resources/read: the connection to send it on, and
// the URI to read.
type ServerReadRequest struct {
	ConnectionID string
	URI          string
}

// An Addressable is a resource with a URI that things outside mesh can
// resolve, so a tool can be handed it in place of the handle.
type Addressable interface {
	Resource
	URI() string
}

// IsText reports whether content of a media type is rendered as text.
func IsText(mediaType string) bool {
	mediaType, err := NormalizeMediaType(mediaType)
	if err != nil {
		return false
	}
	return strings.HasPrefix(mediaType, "text/") ||
		mediaType == "application/json" ||
		strings.HasSuffix(mediaType, "+json")
}
