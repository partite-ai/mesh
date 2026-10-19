package resource

import (
	"context"
	"net/url"
	"strings"

	"github.com/partite-ai/mesh/pkg/serializable"
)

// The reference types a resource appears as in a value. A resource is
// {"$ref":"resource://r1"}, by its handle. Bytes that came with a resource,
// such as an image, are {"$ref":"asset://<id>"}, by the asset that holds them.
const (
	ReferenceType      = "resource"
	AssetReferenceType = "asset"
)

// Reference returns the value a resource appears as, by its handle.
func Reference(handle string) serializable.VReference {
	return serializable.NewReference(ReferenceType, handle)
}

// AssetReference returns the value bytes held in an asset appear as.
func AssetReference(assetID string) serializable.VReference {
	return serializable.NewReference(AssetReferenceType, assetID)
}

// ReadToolName and ReadToolScheme name the tool mesh offers for reading a
// resource whose content was not shown: read_resource, at
// resource:read_resource.
const (
	ReadToolName   = "read_resource"
	ReadToolScheme = "resource"
)

// SourceAsset is the source of a resource mesh made itself, such as an
// attached file or an image a tool returned. Its URI is asset://<id>.
const SourceAsset = "asset"

// MCPSource returns the source of a resource an MCP connection returned.
func MCPSource(connectionID string) string {
	return (&url.URL{Scheme: "mcp", Host: connectionID}).String()
}

// ConnectionOf returns the MCP connection a source names, if it names one.
func ConnectionOf(source string) (string, bool) {
	u, err := url.Parse(source)
	if err != nil || u.Scheme != "mcp" || u.Host == "" {
		return "", false
	}
	return u.Host, true
}

// AssetURI returns the URI of a resource held in an asset.
func AssetURI(assetID string) string {
	return (&url.URL{Scheme: SourceAsset, Host: assetID}).String()
}

// AssetOf returns the asset a resource held in one is, if it is held in one.
func AssetOf(r *Descriptor) (string, bool) {
	if r.Source != SourceAsset {
		return "", false
	}
	u, err := url.Parse(r.URI)
	if err != nil || u.Scheme != SourceAsset || u.Host == "" {
		return "", false
	}
	return u.Host, true
}

// A Descriptor is a resource as whoever made it knows it, before it enters a
// conversation.
type Descriptor struct {
	// Source is where the resource can be read from: MCPSource of the
	// connection that returned it, or SourceAsset.
	Source string

	// URI is the resource's URI, as its source minted it.
	URI string

	Name        string
	Description string
	MimeType    string

	// Meta is the resource's _meta.
	Meta serializable.VMap
}

// A Resource is a resource in a conversation.
type Resource struct {
	// Handle is how the agent refers to the resource: r1, r2, and on, in the
	// order resources entered the conversation.
	Handle string

	Descriptor
}

// FromServer reports whether the resource is one a server returned, as
// opposed to one mesh made.
func (r *Resource) FromServer() bool {
	_, ok := ConnectionOf(r.Source)
	return ok
}

// A Returned is a resource a tool returned, with what came with it.
type Returned struct {
	Resource Descriptor

	// Content is what came with the resource. It is nil for a resource link,
	// a VString for text, and an AssetReference for bytes.
	Content serializable.Value
}

// Content is what reading a resource gives.
type Content struct {
	MimeType string

	// Text is set for a resource that reads as text, and Blob for one that
	// reads as bytes.
	Text string
	Blob []byte
}

// IsText reports whether content of a media type is shown to a model as text.
func IsText(mediaType string) bool {
	mediaType, err := NormalizeMediaType(mediaType)
	if err != nil {
		return false
	}
	return strings.HasPrefix(mediaType, "text/") ||
		mediaType == "application/json" ||
		strings.HasSuffix(mediaType, "+json")
}

// A Reader reads resources.
type Reader interface {
	ReadResource(ctx context.Context, r *Resource) (*Content, error)
}
