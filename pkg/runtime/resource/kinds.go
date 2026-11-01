package resource

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/partite-ai/mesh/pkg/asset"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// openResourceAsset opens the asset a resource is held in. An asset that was
// deleted is content that was deleted.
func openResourceAsset(ctx context.Context, a asset.Asset) (io.ReadCloser, error) {
	rc, err := a.Open(ctx)
	if errors.Is(err, asset.ErrNotFound) {
		return nil, ErrContentNotFound
	}
	return rc, err
}

// A File is a file a client attached to a request.
type File struct {
	asset asset.Asset
}

var _ Opener = (*File)(nil)

func NewFile(a asset.Asset) *File {
	return &File{asset: a}
}

func (f *File) Asset() asset.Asset     { return f.asset }
func (f *File) Kind() Kind             { return KindFile }
func (f *File) UserOnly() bool         { return false }
func (f *File) ReferableByModel() bool { return true }

func (f *File) Summary() Summary {
	return Summary{
		Kind:      KindFile,
		Name:      f.asset.Filename(),
		MediaType: f.asset.ContentType(),
		Size:      optional.Of(f.asset.Size()),
	}
}

func (f *File) Open(ctx context.Context) (io.ReadCloser, error) {
	return openResourceAsset(ctx, f.asset)
}

// A ToolMedia is an image or audio block a tool returned.
type ToolMedia struct {
	asset        asset.Asset
	connectionID string
	userOnly     bool
}

var _ Opener = (*ToolMedia)(nil)

func NewToolMedia(a asset.Asset, connectionID string, userOnly bool) *ToolMedia {
	return &ToolMedia{asset: a, connectionID: connectionID, userOnly: userOnly}
}

func (m *ToolMedia) Asset() asset.Asset     { return m.asset }
func (m *ToolMedia) ConnectionID() string   { return m.connectionID }
func (m *ToolMedia) Kind() Kind             { return KindToolMedia }
func (m *ToolMedia) UserOnly() bool         { return m.userOnly }
func (m *ToolMedia) ReferableByModel() bool { return true }

func (m *ToolMedia) Summary() Summary {
	return Summary{
		Kind:      KindToolMedia,
		MediaType: m.asset.ContentType(),
		Size:      optional.Of(m.asset.Size()),
	}
}

func (m *ToolMedia) Open(ctx context.Context) (io.ReadCloser, error) {
	return openResourceAsset(ctx, m.asset)
}

// An Embedded is a server resource that came with its content: in a tool
// result, or as part of what a read of another resource returned. Mesh keeps
// the content it came with, and the server can be asked for it again.
type Embedded struct {
	asset        asset.Asset
	connectionID string
	uri          string
	name         string
	meta         serializable.VMap
	lastModified optional.Optional[time.Time]
	userOnly     bool
}

var (
	_ Opener      = (*Embedded)(nil)
	_ Fetchable   = (*Embedded)(nil)
	_ Addressable = (*Embedded)(nil)
)

func NewEmbedded(a asset.Asset, connectionID string, uri string, name string, meta serializable.VMap, lastModified optional.Optional[time.Time], userOnly bool) *Embedded {
	return &Embedded{asset: a, connectionID: connectionID, uri: uri, name: name, meta: meta, lastModified: lastModified, userOnly: userOnly}
}

func (e *Embedded) Asset() asset.Asset                         { return e.asset }
func (e *Embedded) ConnectionID() string                       { return e.connectionID }
func (e *Embedded) URI() string                                { return e.uri }
func (e *Embedded) Meta() serializable.VMap                    { return e.meta }
func (e *Embedded) LastModified() optional.Optional[time.Time] { return e.lastModified }
func (e *Embedded) Kind() Kind                                 { return KindEmbedded }
func (e *Embedded) UserOnly() bool                             { return e.userOnly }
func (e *Embedded) ReferableByModel() bool                     { return true }

func (e *Embedded) Summary() Summary {
	return Summary{
		Kind:      KindEmbedded,
		Name:      e.name,
		MediaType: e.asset.ContentType(),
		Size:      optional.Of(e.asset.Size()),
		AsOf:      e.lastModified,
	}
}

func (e *Embedded) Open(ctx context.Context) (io.ReadCloser, error) {
	return openResourceAsset(ctx, e.asset)
}

func (e *Embedded) ServerReadRequest() ServerReadRequest {
	return ServerReadRequest{ConnectionID: e.connectionID, URI: e.uri}
}

// A Link is a server resource mesh knows only by URI. Its content is whatever
// the server answers when asked.
type Link struct {
	connectionID string
	uri          string
	name         string
	description  string
	mediaType    string
	size         optional.Optional[int64]
	meta         serializable.VMap
	userOnly     bool
}

var (
	_ Fetchable   = (*Link)(nil)
	_ Addressable = (*Link)(nil)
)

func NewLink(connectionID string, uri string, name string, description string, mediaType string, size optional.Optional[int64], meta serializable.VMap, userOnly bool) *Link {
	return &Link{connectionID: connectionID, uri: uri, name: name, description: description, mediaType: mediaType, size: size, meta: meta, userOnly: userOnly}
}

func (l *Link) ConnectionID() string    { return l.connectionID }
func (l *Link) URI() string             { return l.uri }
func (l *Link) Meta() serializable.VMap { return l.meta }
func (l *Link) Kind() Kind              { return KindLink }
func (l *Link) UserOnly() bool          { return l.userOnly }
func (l *Link) ReferableByModel() bool  { return true }

func (l *Link) Summary() Summary {
	return Summary{
		Kind:        KindLink,
		Name:        l.name,
		Description: l.description,
		MediaType:   l.mediaType,
		Size:        l.size,
	}
}

func (l *Link) ServerReadRequest() ServerReadRequest {
	return ServerReadRequest{ConnectionID: l.connectionID, URI: l.uri}
}

// A ReadResult is what one read_resource call read: the content of another
// resource at the time it was read, or the part of it the agent asked for.
// The agent asked for it, so its text is shown whole.
type ReadResult struct {
	asset  asset.Asset
	of     string
	readAt time.Time
	offset optional.Optional[int]
	limit  optional.Optional[int]
}

var _ Opener = (*ReadResult)(nil)

func NewReadResult(a asset.Asset, of string, readAt time.Time, offset optional.Optional[int], limit optional.Optional[int]) *ReadResult {
	return &ReadResult{asset: a, of: of, readAt: readAt, offset: offset, limit: limit}
}

func (r *ReadResult) Asset() asset.Asset     { return r.asset }
func (r *ReadResult) Kind() Kind             { return KindReadResult }
func (r *ReadResult) UserOnly() bool         { return false }
func (r *ReadResult) ReferableByModel() bool { return false }

func (r *ReadResult) Summary() Summary {
	return Summary{
		Kind:       KindReadResult,
		MediaType:  r.asset.ContentType(),
		Size:       optional.Of(r.asset.Size()),
		ShowInFull: true,
		Of:         r.of,
		ReadAt:     r.readAt,
		Offset:     r.offset,
		Limit:      r.limit,
	}
}

func (r *ReadResult) Open(ctx context.Context) (io.ReadCloser, error) {
	return openResourceAsset(ctx, r.asset)
}
