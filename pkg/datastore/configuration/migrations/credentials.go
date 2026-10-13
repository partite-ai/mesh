package migrations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
)

// This file moves the credentials the configuration database kept into the
// credential tables. It is part of a migration, so it is written against the
// tables as they were when the credentials were moved, and repeats what the
// credential store writes rather than calling it.

// Dialect is the database a migration runs on.
type Dialect int

const (
	// SQLite is a local mesh's database. It holds one organization's
	// configuration.
	SQLite Dialect = iota
	// Postgres is mesh-enterprise's database. Every row belongs to an
	// organization, named by its "$$org_id" column.
	Postgres
)

// OldCredentials are the credentials the configuration database kept, as the
// credential tables hold them.
type OldCredentials struct {
	credentials []*movedCredential
	// providerConfigs are the model provider configs with their secrets taken
	// out.
	providerConfigs []strippedProviderConfig
}

type movedCredential struct {
	orgID             int64
	ownerKind         string
	ownerID           string
	name              string
	method            string
	metadata          []byte
	tokenGrant        []byte
	accessTokenType   string
	accessTokenExpiry time.Time
	secrets           map[string][]byte
}

type strippedProviderConfig struct {
	id     int64
	config []byte
}

// tokenGrant is how a credential's access token is renewed, as the credential
// tables hold it.
type tokenGrant struct {
	Grant        string    `json:"grant"`
	TokenURL     string    `json:"token_url"`
	ClientID     string    `json:"client_id"`
	Scopes       []string  `json:"scopes,omitempty"`
	ClientExpiry time.Time `json:"client_expiry,omitzero"`
}

// providerSecretFields are the fields of each model provider type's config
// that hold secrets, by the type's number.
var providerSecretFields = map[int][]string{
	1: {"apiKey"},                                     // Anthropic
	2: {"apiKey"},                                     // OpenAI
	3: {"gemini.apiKey", "vertex.serviceAccountKey"}, // Google GenAI
	4: {"apiToken"},                                   // OpenAI-compatible
	5: {"apiKey"},                                     // Fireworks
	6: {"apiKey"},                                     // Cerebras
}

// ReadOldCredentials reads the credentials in the old tables, and the secrets
// in the model provider configs.
func ReadOldCredentials(ctx context.Context, tx *sql.Tx, dialect Dialect) (*OldCredentials, error) {
	r := &oldCredentialReader{tx: tx, dialect: dialect, read: &OldCredentials{}}
	steps := []struct {
		table string
		read  func(context.Context) error
	}{
		{"mcp_connection_oauth_client", r.readMcpOAuth},
		{"mcp_connection_basic_credentials", r.readMcpBasic},
		{"mcp_connection_header_credentials", r.readMcpHeader},
		{"particle_credential", r.readParticleCredentials},
		{"model_provider", r.readModelProviderSecrets},
	}
	for _, step := range steps {
		if err := step.read(ctx); err != nil {
			return nil, fmt.Errorf("read the credentials in %s: %w", step.table, err)
		}
	}
	return r.read, nil
}

// Empty reports whether there is nothing to move.
func (c *OldCredentials) Empty() bool {
	return len(c.credentials) == 0 && len(c.providerConfigs) == 0
}

// Write writes the credentials into the credential tables in tx, sealing
// their secrets with sealer. A credential already there is replaced, so a
// move that was cut short can run again.
func (c *OldCredentials) Write(ctx context.Context, tx *sql.Tx, dialect Dialect, sealer credential.Sealer) error {
	now := time.Now().UTC()
	for _, moved := range c.credentials {
		_, err := tx.ExecContext(ctx, placeholders(dialect, `
			DELETE FROM credential_secret WHERE credential_id IN (
				SELECT id FROM credential WHERE owner_kind = ? AND owner_id = ? AND name = ?)`),
			moved.ownerKind, moved.ownerID, moved.name)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, placeholders(dialect, `DELETE FROM credential WHERE owner_kind = ? AND owner_id = ? AND name = ?`),
			moved.ownerKind, moved.ownerID, moved.name)
		if err != nil {
			return err
		}

		columns := "owner_kind, owner_id, name, method, metadata, token_grant, access_token_type, access_token_expiry, version, created_at, updated_at"
		values := []any{
			moved.ownerKind, moved.ownerID, moved.name, moved.method, moved.metadata, nullBytes(moved.tokenGrant),
			nullString(moved.accessTokenType), timeValue(dialect, moved.accessTokenExpiry), 1, timeValue(dialect, now), timeValue(dialect, now),
		}
		if dialect == Postgres {
			columns = `"$$org_id", ` + columns
			values = append([]any{moved.orgID}, values...)
		}
		var id int64
		err = tx.QueryRowContext(ctx, placeholders(dialect,
			"INSERT INTO credential ("+columns+") VALUES ("+strings.TrimSuffix(strings.Repeat("?, ", len(values)), ", ")+") RETURNING id"),
			values...).Scan(&id)
		if err != nil {
			return fmt.Errorf("write credential %s of %s %s: %w", moved.name, moved.ownerKind, moved.ownerID, err)
		}

		for role, value := range moved.secrets {
			sealed, err := sealer.Seal(value)
			if err != nil {
				return fmt.Errorf("seal the %s secret: %w", role, err)
			}
			if dialect == Postgres {
				_, err = tx.ExecContext(ctx, `INSERT INTO credential_secret ("$$org_id", credential_id, role, value) VALUES ($1, $2, $3, $4)`,
					moved.orgID, id, role, sealed)
			} else {
				_, err = tx.ExecContext(ctx, `INSERT INTO credential_secret (credential_id, role, value) VALUES (?, ?, ?)`, id, role, sealed)
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// StripProviderConfigs takes the secrets out of the model provider configs in
// tx.
func (c *OldCredentials) StripProviderConfigs(ctx context.Context, tx *sql.Tx, dialect Dialect) error {
	update := "UPDATE model_provider SET provider_config = ? WHERE id = ?"
	if dialect == Postgres {
		update = "UPDATE model_provider SET provider_config = $1::jsonb WHERE id = $2"
	}
	for _, stripped := range c.providerConfigs {
		if _, err := tx.ExecContext(ctx, update, string(stripped.config), stripped.id); err != nil {
			return err
		}
	}
	return nil
}

type oldCredentialReader struct {
	tx      *sql.Tx
	dialect Dialect
	read    *OldCredentials
}

// orgColumn is the select list entry for a row's organization.
func (r *oldCredentialReader) orgColumn(table string) string {
	if r.dialect == Postgres {
		return table + `."$$org_id"`
	}
	return "0"
}

func (r *oldCredentialReader) readMcpOAuth(ctx context.Context) error {
	rows, err := r.tx.QueryContext(ctx, `
		SELECT `+r.orgColumn("c")+`, c.connection_id, s.authentication_type, c.client_id, c.client_secret, c.client_expiry, c.scopes, c.token_url,
			t.access_token, t.refresh_token, t.access_token_expiry
		FROM mcp_connection_oauth_client c
		JOIN mcp_connection_http_settings s ON s.connection_id = c.connection_id
		LEFT JOIN mcp_connection_oauth_tokens t ON t.connection_id = c.connection_id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var orgID, connectionID int64
		var authType int
		var clientID, clientSecret, tokenURL string
		var scopes []byte
		var accessToken, refreshToken sql.NullString
		var clientExpiry, accessTokenExpiry any
		if err := rows.Scan(&orgID, &connectionID, &authType, &clientID, &clientSecret, &clientExpiry, &scopes, &tokenURL,
			&accessToken, &refreshToken, &accessTokenExpiry); err != nil {
			return err
		}
		grant := tokenGrant{TokenURL: tokenURL, ClientID: clientID}
		if len(scopes) > 0 && string(scopes) != "null" {
			if err := json.Unmarshal(scopes, &grant.Scopes); err != nil {
				return fmt.Errorf("read the scopes of connection %d: %w", connectionID, err)
			}
		}
		if grant.ClientExpiry, err = storedTime(clientExpiry); err != nil {
			return err
		}
		moved := &movedCredential{
			orgID:     orgID,
			ownerKind: "mcp_connection",
			ownerID:   configuration.McpConnectionID(connectionID).ExternalRepresentation(),
			name:      "authentication",
			metadata:  []byte("{}"),
			secrets:   map[string][]byte{},
		}
		switch authType {
		case 1:
			moved.method = "oauth_client_credentials"
			grant.Grant = "client_credentials"
		case 2:
			moved.method = "oauth_authorization_code"
			grant.Grant = "authorization_code"
		default:
			continue
		}
		if moved.tokenGrant, err = json.Marshal(grant); err != nil {
			return err
		}
		if clientSecret != "" {
			moved.secrets["client_secret"] = []byte(clientSecret)
		}
		if accessToken.String != "" {
			moved.secrets["access_token"] = []byte(accessToken.String)
			if moved.accessTokenExpiry, err = storedTime(accessTokenExpiry); err != nil {
				return err
			}
		}
		if refreshToken.String != "" {
			moved.secrets["refresh_token"] = []byte(refreshToken.String)
		}
		r.read.credentials = append(r.read.credentials, moved)
	}
	return rows.Err()
}

func (r *oldCredentialReader) readMcpBasic(ctx context.Context) error {
	user := "user"
	if r.dialect == Postgres {
		user = `"user"`
	}
	rows, err := r.tx.QueryContext(ctx, `SELECT `+r.orgColumn("c")+`, c.connection_id, c.`+user+`, c.password FROM mcp_connection_basic_credentials c`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var orgID, connectionID int64
		var username, password string
		if err := rows.Scan(&orgID, &connectionID, &username, &password); err != nil {
			return err
		}
		metadata, err := json.Marshal(map[string]string{"username": username})
		if err != nil {
			return err
		}
		r.read.credentials = append(r.read.credentials, &movedCredential{
			orgID:     orgID,
			ownerKind: "mcp_connection",
			ownerID:   configuration.McpConnectionID(connectionID).ExternalRepresentation(),
			name:      "authentication",
			method:    "basic",
			metadata:  metadata,
			secrets:   map[string][]byte{"password": []byte(password)},
		})
	}
	return rows.Err()
}

func (r *oldCredentialReader) readMcpHeader(ctx context.Context) error {
	rows, err := r.tx.QueryContext(ctx, `SELECT `+r.orgColumn("c")+`, c.connection_id, c.name, c.value FROM mcp_connection_header_credentials c`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var orgID, connectionID int64
		var name, value string
		if err := rows.Scan(&orgID, &connectionID, &name, &value); err != nil {
			return err
		}
		metadata, err := json.Marshal(map[string]string{"name": name})
		if err != nil {
			return err
		}
		r.read.credentials = append(r.read.credentials, &movedCredential{
			orgID:     orgID,
			ownerKind: "mcp_connection",
			ownerID:   configuration.McpConnectionID(connectionID).ExternalRepresentation(),
			name:      "authentication",
			method:    "header",
			metadata:  metadata,
			secrets:   map[string][]byte{"value": []byte(value)},
		})
	}
	return rows.Err()
}

// particleMetadata is the stored metadata of a particle credential: the
// particles library's metadata, by its kind.
type particleMetadata struct {
	Kind string          `json:"kind"`
	Body json.RawMessage `json:"body"`
}

// particleOAuth2Metadata is the body of an "oauth2" particle credential's
// metadata, as the particles library writes it.
type particleOAuth2Metadata struct {
	TokenURL string
	ClientID string
	Scopes   []string
	Flow     string
}

// particleAccessToken is an "oauth2" particle credential's access token, as
// the particles library writes it.
type particleAccessToken struct {
	Token     string    `json:"token"`
	Type      string    `json:"type,omitempty"`
	ExpiresAt time.Time `json:"expires_at,omitempty"`
}

func (r *oldCredentialReader) readParticleCredentials(ctx context.Context) error {
	rows, err := r.tx.QueryContext(ctx, `SELECT `+r.orgColumn("c")+`, c.installed_particle_id, c.name, c.method_name, c.metadata_json FROM particle_credential c`)
	if err != nil {
		return err
	}
	type found struct {
		installedID int64
		credential  *movedCredential
	}
	var particles []found
	for rows.Next() {
		var f found
		f.credential = &movedCredential{ownerKind: "installed_particle", secrets: map[string][]byte{}}
		if err := rows.Scan(&f.credential.orgID, &f.installedID, &f.credential.name, &f.credential.method, &f.credential.metadata); err != nil {
			rows.Close()
			return err
		}
		f.credential.ownerID = configuration.InstalledParticleID(f.installedID).ExternalRepresentation()
		particles = append(particles, f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, f := range particles {
		moved := f.credential
		var metadata particleMetadata
		if err := json.Unmarshal(moved.metadata, &metadata); err != nil {
			return fmt.Errorf("read the metadata of particle credential %s: %w", moved.name, err)
		}
		isOAuth := metadata.Kind == "oauth2"
		if isOAuth {
			var oauth particleOAuth2Metadata
			if err := json.Unmarshal(metadata.Body, &oauth); err != nil {
				return fmt.Errorf("read the metadata of particle credential %s: %w", moved.name, err)
			}
			grant := tokenGrant{Grant: "authorization_code", TokenURL: oauth.TokenURL, ClientID: oauth.ClientID, Scopes: oauth.Scopes}
			if oauth.Flow == "client-credentials" {
				grant.Grant = "client_credentials"
			}
			var err error
			if moved.tokenGrant, err = json.Marshal(grant); err != nil {
				return err
			}
		}

		secretRows, err := r.tx.QueryContext(ctx, placeholders(r.dialect,
			`SELECT role, value FROM particle_credential_secret WHERE installed_particle_id = ? AND name = ?`),
			f.installedID, moved.name)
		if err != nil {
			return err
		}
		for secretRows.Next() {
			var role string
			var value []byte
			if err := secretRows.Scan(&role, &value); err != nil {
				secretRows.Close()
				return err
			}
			if isOAuth && role == "access_token" {
				// Credentials set up with an authorization kept the bare token.
				var token particleAccessToken
				if err := json.Unmarshal(value, &token); err != nil || token.Token == "" {
					token = particleAccessToken{Token: string(value)}
				}
				value = []byte(token.Token)
				moved.accessTokenType = token.Type
				moved.accessTokenExpiry = token.ExpiresAt
			}
			moved.secrets[role] = value
		}
		secretRows.Close()
		if err := secretRows.Err(); err != nil {
			return err
		}
		r.read.credentials = append(r.read.credentials, moved)
	}
	return nil
}

func (r *oldCredentialReader) readModelProviderSecrets(ctx context.Context) error {
	rows, err := r.tx.QueryContext(ctx, `SELECT `+r.orgColumn("p")+`, p.id, p.provider_type, p.provider_config FROM model_provider p`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var orgID, id int64
		var providerType int
		var config []byte
		if err := rows.Scan(&orgID, &id, &providerType, &config); err != nil {
			return err
		}
		fields, known := providerSecretFields[providerType]
		if !known || len(config) == 0 {
			continue
		}
		public, secrets, err := splitProviderSecrets(config, fields)
		if err != nil {
			return fmt.Errorf("read the config of model provider %d: %w", id, err)
		}
		if len(secrets) == 0 {
			continue
		}
		r.read.credentials = append(r.read.credentials, &movedCredential{
			orgID:     orgID,
			ownerKind: "model_provider",
			ownerID:   configuration.ModelProviderID(id).ExternalRepresentation(),
			name:      "secrets",
			method:    "provider_secrets",
			metadata:  []byte("{}"),
			secrets:   secrets,
		})
		r.read.providerConfigs = append(r.read.providerConfigs, strippedProviderConfig{id: id, config: public})
	}
	return rows.Err()
}

// splitProviderSecrets removes the string fields at the dotted paths in
// secretFields from a provider config. It returns the config without them,
// and the values it removed by path.
func splitProviderSecrets(config []byte, secretFields []string) ([]byte, map[string][]byte, error) {
	var fields map[string]any
	if err := json.Unmarshal(config, &fields); err != nil {
		return nil, nil, err
	}
	secrets := map[string][]byte{}
	for _, path := range secretFields {
		names := strings.Split(path, ".")
		parent := fields
		for _, name := range names[:len(names)-1] {
			next, ok := parent[name].(map[string]any)
			if !ok {
				parent = nil
				break
			}
			parent = next
		}
		if parent == nil {
			continue
		}
		name := names[len(names)-1]
		value, ok := parent[name].(string)
		if !ok {
			continue
		}
		delete(parent, name)
		if value != "" {
			secrets[path] = []byte(value)
		}
	}
	public, err := json.Marshal(fields)
	if err != nil {
		return nil, nil, err
	}
	return public, secrets, nil
}

// placeholders turns a query's ? placeholders into Postgres's numbered ones.
func placeholders(dialect Dialect, query string) string {
	if dialect != Postgres {
		return query
	}
	var out strings.Builder
	n := 0
	for _, c := range query {
		if c == '?' {
			n++
			fmt.Fprintf(&out, "$%d", n)
			continue
		}
		out.WriteRune(c)
	}
	return out.String()
}

// timeValue is how a time is written: SQLite keeps the text mesh's driver
// writes. A zero time is NULL.
func timeValue(dialect Dialect, t time.Time) any {
	if t.IsZero() {
		return nil
	}
	if dialect == SQLite {
		return t.Format("2006-01-02 15:04:05.999999999-07:00")
	}
	return t
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullBytes(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return b
}

// storedTime reads a nullable timestamp column, which SQLite may hand back as
// text.
func storedTime(value any) (time.Time, error) {
	switch v := value.(type) {
	case nil:
		return time.Time{}, nil
	case time.Time:
		return v, nil
	case []byte:
		return parseStoredTime(string(v))
	case string:
		return parseStoredTime(v)
	}
	return time.Time{}, fmt.Errorf("unexpected timestamp %T", value)
}

func parseStoredTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05.999999999", "2006-01-02T15:04:05.999999999"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, errors.New("unreadable timestamp " + s)
}
