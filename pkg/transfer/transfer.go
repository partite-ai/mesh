// Package transfer moves content over HTTP by short-lived URLs this server
// serves: a GET reads content, and a PUT writes it.
//
// A URL names a grant by an unguessable token, and the token is the entire
// credential. Nothing about the client redeeming it is examined — no cookie,
// header, or session — which is what lets whoever asked for the URL hand it
// to a separate process that shares none of those. The defenses are that a
// token cannot be guessed and that it stops working within minutes.
//
// A grant says where content is, not the content: the name of a content
// store, such as a workspace's files or the blobs, and a payload the store
// reads to find the content again. Grants are kept in a GrantStore, in memory
// for one node or shared for several, and a ContentStore registered on the
// Service serves them. A feature
// whose backend can make its own URLs, such as presigned S3 URLs, uses those
// instead, and the bytes don't pass through this server.
package transfer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/baseurl"
)

// DownloadMountPath and UploadMountPath are where a Service's handlers are
// mounted. The token is the segment after each.
const (
	DownloadMountPath = "/downloads"
	UploadMountPath   = "/uploads"
)

// A Direction is which way a grant moves content.
type Direction string

const (
	// DirectionDownload is a grant a GET reads content from.
	DirectionDownload Direction = "download"
	// DirectionUpload is a grant a PUT writes content to.
	DirectionUpload Direction = "upload"
)

// A Grant is what a token redeems to. It is JSON, so a GrantStore can keep it
// anywhere.
type Grant struct {
	// Store names the ContentStore that serves the grant.
	Store string `json:"store"`
	// Direction is never redeemed as the other.
	Direction Direction `json:"direction"`
	// Payload is what the content store reads to find the content.
	Payload json.RawMessage `json:"payload"`
}

// A GrantStore keeps grants under tokens an attacker cannot guess, and stops
// honoring one once its TTL has passed.
//
// Redemption is not single-use: a download process may retry a dropped
// transfer or make several ranged requests against one URL. Expiry, not a use
// count, is what bounds a URL.
type GrantStore interface {
	// Issue keeps grant and returns the token that redeems it. ctx is the
	// request the URL is made for; a store may record in the grant's
	// payload what serving the grant needs of it, for a content store that
	// reads it back.
	Issue(ctx context.Context, grant Grant, ttl time.Duration) (token string, expiresAt time.Time, err error)
	// Redeem returns the live grant token names, or false for a token that
	// is unknown or expired.
	Redeem(ctx context.Context, token string) (Grant, bool)
}

// A Download is content a download URL serves.
type Download struct {
	// Content is served with ranged and conditional requests when it is an
	// io.ReadSeeker.
	Content io.Reader
	// Name is the file name the content is saved as, or empty for
	// "download".
	Name string
	// Size is the length of the content, or -1 when it isn't known.
	Size    int64
	ModTime time.Time

	closer io.Closer
}

// NewDownload returns a download of content, of unknown size, that closes
// closer when it is closed.
func NewDownload(content io.Reader, closer io.Closer) *Download {
	return &Download{Content: content, Size: -1, closer: closer}
}

func (d *Download) Close() error {
	return d.closer.Close()
}

var (
	// ErrExists is returned by ContentStore.Put for content that is already
	// there.
	ErrExists = errors.New("the content already exists")
	// ErrRejected is returned by ContentStore.Put for a body that isn't what
	// the grant takes, such as one of the wrong size or digest.
	ErrRejected = errors.New("the body isn't what the upload takes")
)

// A ContentStore is where transfer URLs read and write one kind of content.
type ContentStore interface {
	// OpenDownload opens the content a download grant's payload names.
	OpenDownload(ctx context.Context, payload json.RawMessage) (*Download, error)
	// Put writes body as the content an upload grant's payload names. A
	// Put that fails leaves nothing behind.
	Put(ctx context.Context, payload json.RawMessage, body io.Reader) error
}

// A Service issues the URLs of the content stores registered on it, and
// serves them.
type Service struct {
	grants GrantStore

	mu     sync.RWMutex
	stores map[string]ContentStore
}

func NewService(grants GrantStore) *Service {
	return &Service{grants: grants, stores: map[string]ContentStore{}}
}

// Register serves the grants of the content store name with store.
func (s *Service) Register(name string, store ContentStore) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stores[name] = store
}

func (s *Service) contentStore(name string) (ContentStore, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	store, ok := s.stores[name]
	return store, ok
}

// GenerateURL returns a URL under the base URL of ctx that serves grant for
// ttl: a GET of it reads the content for a download grant, and a PUT to it
// writes the content for an upload grant.
func (s *Service) GenerateURL(ctx context.Context, grant Grant, ttl time.Duration) (string, time.Time, error) {
	// The URL has to name the host the caller reaches this server on, so
	// it can only be made for a request that came over HTTP.
	base := baseurl.BaseURL(ctx)
	if base == nil {
		return "", time.Time{}, errors.New("transfer: no base URL to make a URL under for this request")
	}
	if _, ok := s.contentStore(grant.Store); !ok {
		return "", time.Time{}, fmt.Errorf("transfer: no content store %q is registered", grant.Store)
	}
	var mountPath string
	switch grant.Direction {
	case DirectionDownload:
		mountPath = DownloadMountPath
	case DirectionUpload:
		mountPath = UploadMountPath
	default:
		return "", time.Time{}, fmt.Errorf("transfer: a grant can't move content %q", grant.Direction)
	}
	token, expiresAt, err := s.grants.Issue(ctx, grant, ttl)
	if err != nil {
		return "", time.Time{}, err
	}
	return base.JoinPath(mountPath, token).String(), expiresAt, nil
}

// Mount mounts the download and upload handlers on mux. They take no other
// credential than the token in the URL, so they go in front of no
// authentication.
func (s *Service) Mount(mux *http.ServeMux) {
	mux.HandleFunc("GET "+DownloadMountPath+"/{token}", s.serveDownload)
	mux.HandleFunc("PUT "+UploadMountPath+"/{token}", s.serveUpload)
}

// redeem returns the grant token names, if it moves content in direction,
// and the content store that serves it.
func (s *Service) redeem(ctx context.Context, token string, direction Direction) (Grant, ContentStore, bool) {
	grant, ok := s.grants.Redeem(ctx, token)
	if !ok || grant.Direction != direction {
		return Grant{}, nil, false
	}
	store, ok := s.contentStore(grant.Store)
	if !ok {
		return Grant{}, nil, false
	}
	return grant, store, true
}
