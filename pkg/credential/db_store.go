package credential

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"time"

	"golang.org/x/oauth2"

	credentialdb "github.com/partite-ai/mesh/pkg/datastore/credential"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/optional"
)

var (
	readTransaction = &tx.Opts{ReadOnly: true}
	// A renewal is its own unit of work: the new token stays stored whatever
	// happens to the work that asked for it.
	renewTransaction = &tx.Opts{ForceNewTransaction: true}
)

// DBStore is the Store over a database that one process uses. Its secrets are
// sealed with a Sealer.
type DBStore struct {
	db          *tx.DB
	sealer      Sealer
	credentials credentialdb.CredentialQueries
	secrets     credentialdb.CredentialSecretQueries

	// updateMu keeps this process's updates from overlapping, since it is the
	// only process using the database.
	updateMu sync.Mutex
}

var _ Store = (*DBStore)(nil)

// NewDBStore returns a Store over db.
func NewDBStore(db *tx.DB, sealer Sealer) *DBStore {
	return &DBStore{
		db:          db,
		sealer:      sealer,
		credentials: credentialdb.NewCredentialQueries(db),
		secrets:     credentialdb.NewCredentialSecretQueries(db),
	}
}

func (s *DBStore) Describe(ctx context.Context, key Key) (*Description, error) {
	return tx.DoTx(ctx, s.db, readTransaction, func(ctx context.Context) (*Description, error) {
		row, err := s.row(ctx, key, credentialdb.LockModeNone)
		if err != nil {
			return nil, err
		}
		return s.describe(ctx, row)
	})
}

func (s *DBStore) List(ctx context.Context, owner Owner) ([]*Description, error) {
	return tx.DoTx(ctx, s.db, readTransaction, func(ctx context.Context) ([]*Description, error) {
		rows, err := s.credentials.FindCredentials(ctx, string(owner.Kind), owner.ID)
		if err != nil {
			return nil, err
		}
		described := make([]*Description, 0, len(rows))
		for _, row := range rows {
			d, err := s.describe(ctx, row)
			if err != nil {
				return nil, err
			}
			described = append(described, d)
		}
		return described, nil
	})
}

func (s *DBStore) Secret(ctx context.Context, key Key, role SecretRole) ([]byte, error) {
	return tx.DoTx(ctx, s.db, readTransaction, func(ctx context.Context) ([]byte, error) {
		row, err := s.row(ctx, key, credentialdb.LockModeNone)
		if err != nil {
			return nil, err
		}
		return s.secret(ctx, row.ID, role)
	})
}

func (s *DBStore) AccessToken(ctx context.Context, key Key) (*oauth2.Token, error) {
	return tx.DoTx(ctx, s.db, readTransaction, func(ctx context.Context) (*oauth2.Token, error) {
		row, err := s.row(ctx, key, credentialdb.LockModeNone)
		if err != nil {
			return nil, err
		}
		return s.storedToken(ctx, row)
	})
}

func (s *DBStore) Renew(ctx context.Context, key Key, renew func(ctx context.Context, current *Renewal) (*oauth2.Token, error)) (*oauth2.Token, error) {
	// No transaction stays open while renew runs: SQLite has one writer. The
	// one process using the database keeps its renewals of a credential from
	// overlapping.
	current, err := tx.DoTx(ctx, s.db, readTransaction, func(ctx context.Context) (*Renewal, error) {
		return s.ReadRenewal(ctx, key, credentialdb.LockModeNone)
	})
	if err != nil {
		return nil, err
	}
	token, err := renew(ctx, current)
	if err != nil {
		return nil, err
	}
	if token == nil {
		return current.Token, nil
	}
	return tx.DoTx(ctx, s.db, renewTransaction, func(ctx context.Context) (*oauth2.Token, error) {
		return s.WriteRenewal(ctx, key, current, token, credentialdb.LockModeNone)
	})
}

func (s *DBStore) ForgetAccessToken(ctx context.Context, key Key, accessToken string) error {
	_, err := tx.DoTx(ctx, s.db, renewTransaction, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, s.ForgetAccessTokenIn(ctx, key, accessToken, credentialdb.LockModeNone)
	})
	return err
}

// ReadRenewal reads what renewing a credential's access token needs, reading
// its row with lockMode. It runs in the transaction of ctx.
func (s *DBStore) ReadRenewal(ctx context.Context, key Key, lockMode credentialdb.LockMode) (*Renewal, error) {
	row, err := s.row(ctx, key, lockMode)
	if err != nil {
		return nil, err
	}
	grant, err := decodeOAuth(row.TokenGrant)
	if err != nil {
		return nil, err
	}
	current := &Renewal{OAuth: grant}
	if current.Token, err = s.storedToken(ctx, row); err != nil {
		return nil, err
	}
	if current.ClientSecret, err = s.optionalSecret(ctx, row.ID, SecretRoleClientSecret); err != nil {
		return nil, err
	}
	if current.RefreshToken, err = s.optionalSecret(ctx, row.ID, SecretRoleRefreshToken); err != nil {
		return nil, err
	}
	return current, nil
}

// WriteRenewal stores token, which a renewal that read current got, and its
// refresh token if it has one, and returns the token as stored. When the
// credential was replaced since current was read, it stores nothing and
// returns what Renew does then. It reads the credential's row with lockMode,
// and runs in the transaction of ctx.
func (s *DBStore) WriteRenewal(ctx context.Context, key Key, current *Renewal, token *oauth2.Token, lockMode credentialdb.LockMode) (*oauth2.Token, error) {
	stored, err := s.ReadRenewal(ctx, key, lockMode)
	if err != nil {
		return nil, err
	}
	if !renewsStored(current, stored) {
		return replacedDuringRenewal(stored)
	}
	row, err := s.row(ctx, key, credentialdb.LockModeNone)
	if err != nil {
		return nil, err
	}
	if err := s.writeSecret(ctx, row.ID, SecretRoleAccessToken, []byte(token.AccessToken)); err != nil {
		return nil, err
	}
	if token.RefreshToken != "" {
		if err := s.writeSecret(ctx, row.ID, SecretRoleRefreshToken, []byte(token.RefreshToken)); err != nil {
			return nil, err
		}
	}
	_, err = s.credentials.SetCredentialAccessToken(ctx, &credentialdb.SetCredentialAccessTokenParams{
		ID:                row.ID,
		AccessTokenType:   optionalString(token.TokenType),
		AccessTokenExpiry: optionalTime(token.Expiry),
	})
	if err != nil {
		return nil, err
	}
	return &oauth2.Token{AccessToken: token.AccessToken, TokenType: token.TokenType, Expiry: token.Expiry}, nil
}

// ForgetAccessTokenIn removes the stored access token if it is accessToken,
// reading the credential's row with lockMode. It runs in the transaction of
// ctx.
func (s *DBStore) ForgetAccessTokenIn(ctx context.Context, key Key, accessToken string, lockMode credentialdb.LockMode) error {
	row, err := s.row(ctx, key, lockMode)
	if err != nil {
		return err
	}
	stored, err := s.optionalSecret(ctx, row.ID, SecretRoleAccessToken)
	if err != nil || string(stored) != accessToken {
		return err
	}
	if err := s.secrets.DeleteCredentialSecret(ctx, row.ID, string(SecretRoleAccessToken)); err != nil {
		return err
	}
	_, err = s.credentials.SetCredentialAccessToken(ctx, &credentialdb.SetCredentialAccessTokenParams{ID: row.ID})
	return err
}

func (s *DBStore) Put(ctx context.Context, key Key, credential *Credential) error {
	metadata := []byte(credential.Metadata)
	if len(metadata) == 0 {
		metadata = []byte("{}")
	}
	var oauthJSON optional.Optional[[]byte]
	if credential.OAuth != nil {
		encoded, err := json.Marshal(credential.OAuth)
		if err != nil {
			return err
		}
		oauthJSON = optional.Of(encoded)
	}

	_, err := tx.DoTx(ctx, s.db, nil, func(ctx context.Context) (struct{}, error) {
		params := &credentialdb.UpsertCredentialParams{
			OwnerKind:  string(key.Owner.Kind),
			OwnerID:    key.Owner.ID,
			Name:       key.Name,
			Method:     credential.Method,
			Metadata:   metadata,
			TokenGrant: oauthJSON,
		}
		prior, err := s.row(ctx, key, credentialdb.LockModeNone)
		switch {
		case errors.Is(err, ErrNotFound):
		case err != nil:
			return struct{}{}, err
		case prior.Method != credential.Method:
			if err := s.secrets.DeleteCredentialSecrets(ctx, prior.ID); err != nil {
				return struct{}{}, err
			}
		default:
			priorGrant, err := decodeOAuth(prior.TokenGrant)
			if err != nil {
				return struct{}{}, err
			}
			grant, err := decodeOAuth(oauthJSON)
			if err != nil {
				return struct{}{}, err
			}
			// Tokens are issued under a grant, so a new grant makes them
			// useless.
			if !reflect.DeepEqual(priorGrant, grant) {
				for _, role := range []SecretRole{SecretRoleAccessToken, SecretRoleRefreshToken} {
					if err := s.secrets.DeleteCredentialSecret(ctx, prior.ID, string(role)); err != nil {
						return struct{}{}, err
					}
				}
				break
			}
			params.AccessTokenType = prior.AccessTokenType
			params.AccessTokenExpiry = prior.AccessTokenExpiry
		}
		if credential.Token != nil {
			params.AccessTokenType = optionalString(credential.Token.TokenType)
			params.AccessTokenExpiry = optionalTime(credential.Token.Expiry)
		}

		row, err := s.credentials.UpsertCredential(ctx, params)
		if err != nil {
			return struct{}{}, err
		}
		for role, value := range credential.Secrets {
			if err := s.writeSecret(ctx, row.ID, role, value); err != nil {
				return struct{}{}, err
			}
		}
		if credential.Token != nil {
			if err := s.writeSecret(ctx, row.ID, SecretRoleAccessToken, []byte(credential.Token.AccessToken)); err != nil {
				return struct{}{}, err
			}
			// A refresh token belongs to the token it came with.
			if credential.Token.RefreshToken != "" {
				err = s.writeSecret(ctx, row.ID, SecretRoleRefreshToken, []byte(credential.Token.RefreshToken))
			} else {
				err = s.secrets.DeleteCredentialSecret(ctx, row.ID, string(SecretRoleRefreshToken))
			}
			if err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	})
	return err
}

func (s *DBStore) Delete(ctx context.Context, key Key) error {
	_, err := tx.DoTx(ctx, s.db, nil, func(ctx context.Context) (struct{}, error) {
		row, err := s.row(ctx, key, credentialdb.LockModeNone)
		if errors.Is(err, ErrNotFound) {
			return struct{}{}, nil
		}
		if err != nil {
			return struct{}{}, err
		}
		if err := s.secrets.DeleteCredentialSecrets(ctx, row.ID); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, s.credentials.DeleteCredential(ctx, string(key.Owner.Kind), key.Owner.ID, key.Name)
	})
	return err
}

func (s *DBStore) DeleteOwner(ctx context.Context, owner Owner) error {
	_, err := tx.DoTx(ctx, s.db, nil, func(ctx context.Context) (struct{}, error) {
		rows, err := s.credentials.FindCredentials(ctx, string(owner.Kind), owner.ID)
		if err != nil {
			return struct{}{}, err
		}
		for _, row := range rows {
			if err := s.secrets.DeleteCredentialSecrets(ctx, row.ID); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, s.credentials.DeleteOwnerCredentials(ctx, string(owner.Kind), owner.ID)
	})
	return err
}

func (s *DBStore) Read(ctx context.Context, key Key) (*Stored, error) {
	return tx.DoTx(ctx, s.db, readTransaction, func(ctx context.Context) (*Stored, error) {
		return s.ReadIn(ctx, key, credentialdb.LockModeNone)
	})
}

func (s *DBStore) Update(ctx context.Context, key Key, change func(current *Stored) (*Credential, error)) error {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	_, err := tx.DoTx(ctx, s.db, nil, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, s.UpdateIn(ctx, key, credentialdb.LockModeNone, change)
	})
	return err
}

// ReadIn reads a credential with every secret but its access token, reading
// its row with lockMode. It runs in the transaction of ctx.
func (s *DBStore) ReadIn(ctx context.Context, key Key, lockMode credentialdb.LockMode) (*Stored, error) {
	row, err := s.row(ctx, key, lockMode)
	if err != nil {
		return nil, err
	}
	sealed, err := s.secrets.FindCredentialSecrets(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	stored := &Stored{Method: row.Method, Metadata: json.RawMessage(row.Metadata), Secrets: map[SecretRole][]byte{}}
	for _, secret := range sealed {
		role := SecretRole(secret.Role)
		if role == SecretRoleAccessToken {
			continue
		}
		value, err := s.sealer.Open(secret.Value)
		if err != nil {
			return nil, fmt.Errorf("open the %s secret: %w", role, err)
		}
		stored.Secrets[role] = value
	}
	return stored, nil
}

// UpdateIn is Update, reading the credential's row with lockMode. It runs in
// the transaction of ctx.
func (s *DBStore) UpdateIn(ctx context.Context, key Key, lockMode credentialdb.LockMode, change func(current *Stored) (*Credential, error)) error {
	current, err := s.ReadIn(ctx, key, lockMode)
	if err != nil {
		return err
	}
	next, err := change(current)
	if err != nil || next == nil {
		return err
	}
	if err := s.Put(ctx, key, next); err != nil {
		return err
	}
	row, err := s.row(ctx, key, credentialdb.LockModeNone)
	if err != nil {
		return err
	}
	for role := range current.Secrets {
		if _, ok := next.Secrets[role]; ok {
			continue
		}
		if err := s.secrets.DeleteCredentialSecret(ctx, row.ID, string(role)); err != nil {
			return err
		}
	}
	return nil
}

func (s *DBStore) FindKeys(ctx context.Context, method string) ([]Key, error) {
	return tx.DoTx(ctx, s.db, readTransaction, func(ctx context.Context) ([]Key, error) {
		rows, err := s.credentials.FindCredentialsByMethod(ctx, method)
		if err != nil {
			return nil, err
		}
		keys := make([]Key, 0, len(rows))
		for _, row := range rows {
			keys = append(keys, Key{Owner: Owner{Kind: OwnerKind(row.OwnerKind), ID: row.OwnerID}, Name: row.Name})
		}
		return keys, nil
	})
}

func (s *DBStore) row(ctx context.Context, key Key, lockMode credentialdb.LockMode) (*credentialdb.Credential, error) {
	row, err := s.credentials.GetCredential(ctx, string(key.Owner.Kind), key.Owner.ID, key.Name, lockMode)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return row, err
}

func (s *DBStore) describe(ctx context.Context, row *credentialdb.Credential) (*Description, error) {
	grant, err := decodeOAuth(row.TokenGrant)
	if err != nil {
		return nil, err
	}
	stored, err := s.secrets.FindCredentialSecrets(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	roles := make([]SecretRole, 0, len(stored))
	for _, secret := range stored {
		roles = append(roles, SecretRole(secret.Role))
	}
	return &Description{
		Key:      Key{Owner: Owner{Kind: OwnerKind(row.OwnerKind), ID: row.OwnerID}, Name: row.Name},
		Method:   row.Method,
		Metadata: json.RawMessage(row.Metadata),
		OAuth:    grant,
		Roles:    roles,
	}, nil
}

// storedToken returns the access token stored for a credential, or nil when
// there is none.
func (s *DBStore) storedToken(ctx context.Context, row *credentialdb.Credential) (*oauth2.Token, error) {
	value, err := s.optionalSecret(ctx, row.ID, SecretRoleAccessToken)
	if err != nil || value == nil {
		return nil, err
	}
	return &oauth2.Token{
		AccessToken: string(value),
		TokenType:   row.AccessTokenType.Value(),
		Expiry:      row.AccessTokenExpiry.Value(),
	}, nil
}

func (s *DBStore) secret(ctx context.Context, id credentialdb.CredentialID, role SecretRole) ([]byte, error) {
	sealed, err := s.secrets.GetCredentialSecret(ctx, id, string(role))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	value, err := s.sealer.Open(sealed)
	if err != nil {
		return nil, fmt.Errorf("open the %s secret: %w", role, err)
	}
	return value, nil
}

// optionalSecret returns a secret, or nil when it is not set.
func (s *DBStore) optionalSecret(ctx context.Context, id credentialdb.CredentialID, role SecretRole) ([]byte, error) {
	value, err := s.secret(ctx, id, role)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	return value, err
}

func (s *DBStore) writeSecret(ctx context.Context, id credentialdb.CredentialID, role SecretRole, value []byte) error {
	sealed, err := s.sealer.Seal(value)
	if err != nil {
		return fmt.Errorf("seal the %s secret: %w", role, err)
	}
	return s.secrets.UpsertCredentialSecret(ctx, id, string(role), sealed)
}

func decodeOAuth(encoded optional.Optional[[]byte]) (*OAuth, error) {
	if !encoded.HasValue() {
		return nil, nil
	}
	var grant OAuth
	if err := json.Unmarshal(encoded.Value(), &grant); err != nil {
		return nil, fmt.Errorf("read the OAuth grant: %w", err)
	}
	return &grant, nil
}

func optionalString(s string) optional.Optional[string] {
	if s == "" {
		return optional.Nil[string]()
	}
	return optional.Of(s)
}

func optionalTime(t time.Time) optional.Optional[time.Time] {
	if t.IsZero() {
		return optional.Nil[time.Time]()
	}
	return optional.Of(t)
}
