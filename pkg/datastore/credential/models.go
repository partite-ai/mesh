package credential

import (
	"context"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/optional"
)

//go:generate go run github.com/partite-ai/modelg/cmd/modelg

type CredentialID = common.EntityID[Credential]

type EncodedCredentialID = common.EncodedID[Credential]

func init() {
	common.RegisterIDType[Credential]("cred")
}

// A Credential is one credential that something mesh keeps, such as an MCP
// connection or an installed particle, uses to reach another system. Its owner
// and name identify it. The secrets are in credential_secret, sealed.
type Credential struct {
	ID        CredentialID `modelg:"pk,computed"`
	OwnerKind string       `modelg:"immutable"`
	OwnerID   string       `modelg:"immutable"`
	Name      string       `modelg:"immutable"`
	Method    string
	// Metadata is the owner's description of the credential, as JSON. It is
	// never secret.
	Metadata []byte
	// TokenGrant is the OAuth grant that renews the access token, as JSON,
	// for a credential whose access token mesh keeps current.
	TokenGrant        optional.Optional[[]byte]
	AccessTokenType   optional.Optional[string]
	AccessTokenExpiry optional.Optional[time.Time]
	// Version is incremented on every change, so a refresh can tell whether another
	// one got there first.
	Version   int64
	CreatedAt time.Time `modelg:"computed"`
	UpdatedAt time.Time `modelg:"computed"`
}

// A CredentialSecret is one sealed secret of a credential.
type CredentialSecret struct {
	CredentialID CredentialID
	Role         string
	Value        []byte
}

type UpsertCredentialParams struct {
	OwnerKind         string
	OwnerID           string
	Name              string
	Method            string
	Metadata          []byte
	TokenGrant        optional.Optional[[]byte]
	AccessTokenType   optional.Optional[string]
	AccessTokenExpiry optional.Optional[time.Time]
}

type SetCredentialAccessTokenParams struct {
	ID                CredentialID
	AccessTokenType   optional.Optional[string]
	AccessTokenExpiry optional.Optional[time.Time]
}

type credentialQueries interface {
	UpsertCredential(ctx context.Context, params *UpsertCredentialParams) (*Credential, error)
	GetCredential(ctx context.Context, ownerKind, ownerID, name string, lockMode LockMode) (*Credential, error)
	FindCredentials(ctx context.Context, ownerKind, ownerID string) ([]*Credential, error)
	FindCredentialsByMethod(ctx context.Context, method string) ([]*Credential, error)
	SetCredentialAccessToken(ctx context.Context, params *SetCredentialAccessTokenParams) (*Credential, error)
	DeleteCredential(ctx context.Context, ownerKind, ownerID, name string) error
	DeleteOwnerCredentials(ctx context.Context, ownerKind, ownerID string) error
}

type credentialSecretQueries interface {
	UpsertCredentialSecret(ctx context.Context, credentialID CredentialID, role string, value []byte) error
	GetCredentialSecret(ctx context.Context, credentialID CredentialID, role string) ([]byte, error)
	FindCredentialSecrets(ctx context.Context, credentialID CredentialID) ([]*CredentialSecret, error)
	DeleteCredentialSecret(ctx context.Context, credentialID CredentialID, role string) error
	DeleteCredentialSecrets(ctx context.Context, credentialID CredentialID) error
}

// LockMode is how a query locks the rows it reads. SQLite has no row locks,
// so only LockModeNone works there.
type LockMode int

const (
	LockModeNone LockMode = iota
	LockModeForUpdate
)

func (m LockMode) SQLText(mode string) string {
	switch m {
	case LockModeNone:
		return ""
	case LockModeForUpdate:
		return "FOR UPDATE"
	}
	panic("invalid lock mode")
}
