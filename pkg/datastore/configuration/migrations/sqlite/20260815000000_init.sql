-- +goose Up

CREATE TABLE model_provider (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    name                TEXT NOT NULL,
    description         TEXT,
    provider_type       INTEGER NOT NULL,
    provider_config     TEXT,
    tags                TEXT,
    created_at          TIMESTAMP NOT NULL,
    updated_at          TIMESTAMP NOT NULL
);

CREATE UNIQUE INDEX idx_model_provider_name ON model_provider (name);
CREATE INDEX idx_model_provider_created_at ON model_provider (created_at);

CREATE VIRTUAL TABLE model_provider_search USING fts5(name, description, content='', contentless_delete=1);

-- +goose StatementBegin
CREATE TRIGGER sync_model_provider_search_insert AFTER INSERT ON model_provider
BEGIN
    INSERT INTO model_provider_search (rowid, name, description)
    SELECT id, name, description FROM model_provider WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_model_provider_search_update AFTER UPDATE ON model_provider
BEGIN
    INSERT OR REPLACE INTO model_provider_search(rowid, name, description)
    SELECT id, name, description FROM model_provider WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_model_provider_search_delete AFTER DELETE ON model_provider
BEGIN
    DELETE FROM model_provider_search WHERE rowid = OLD.id;
END;
-- +goose StatementEnd

CREATE TABLE model_profile (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    name                TEXT NOT NULL,
    description         TEXT,
    provider_id         INTEGER NOT NULL,
    profile_config      TEXT NOT NULL,
    tags                TEXT,
    created_at          TIMESTAMP NOT NULL,
    updated_at          TIMESTAMP NOT NULL,
    FOREIGN KEY (provider_id) REFERENCES model_provider(id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX idx_model_profile_name ON model_profile (provider_id, name);
CREATE INDEX idx_model_profile_provider_id ON model_profile (provider_id);

CREATE VIEW model_profile_search_view AS
    SELECT
        mp.id AS id,
        mp.name AS name,
        mp.description AS description,
        m.name AS provider_name,
        m.id AS provider_id
    FROM model_profile mp
    INNER JOIN model_provider m ON mp.provider_id = m.id;

CREATE VIRTUAL TABLE model_profile_search USING fts5(name, description, provider_name, content='', contentless_delete=1);

-- +goose StatementBegin
CREATE TRIGGER sync_model_profile_search_insert AFTER INSERT ON model_profile
BEGIN
    INSERT INTO model_profile_search (rowid, name, description, provider_name)
    SELECT id, name, description, provider_name FROM model_profile_search_view WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_model_profile_search_update AFTER UPDATE ON model_profile
BEGIN
    INSERT OR REPLACE INTO model_profile_search(rowid, name, description, provider_name)
    SELECT id, name, description, provider_name FROM model_profile_search_view WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_model_profile_search_update_2 AFTER UPDATE ON model_provider
BEGIN
    INSERT OR REPLACE INTO model_profile_search(rowid, name, description, provider_name)
    SELECT id, name, description, provider_name FROM model_profile_search_view WHERE provider_id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_model_profile_search_delete AFTER DELETE ON model_profile
BEGIN
    DELETE FROM model_profile_search WHERE rowid = OLD.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_model_profile_search_delete_2 BEFORE DELETE ON model_provider
BEGIN
    DELETE FROM model_profile_search WHERE rowid IN (
        SELECT id FROM model_profile WHERE provider_id = OLD.id
    );
END;
-- +goose StatementEnd

CREATE TABLE model_set (
    id                       INTEGER PRIMARY KEY AUTOINCREMENT,
    name                     TEXT NOT NULL,
    description              TEXT,
    default_model_profile_id INTEGER NOT NULL,
    tags                     TEXT,
    created_at               TIMESTAMP NOT NULL,
    updated_at               TIMESTAMP NOT NULL,

    FOREIGN KEY (default_model_profile_id) REFERENCES model_profile(id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX idx_model_set_name ON model_set (name);
CREATE INDEX idx_model_set_created_at ON model_set (created_at);

CREATE VIRTUAL TABLE model_set_search USING fts5(name, description, content='', contentless_delete=1);

-- +goose StatementBegin
CREATE TRIGGER sync_model_set_search_insert AFTER INSERT ON model_set
BEGIN
    INSERT INTO model_set_search (rowid, name, description)
    SELECT id, name, description FROM model_set WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_model_set_search_update AFTER UPDATE ON model_set
BEGIN
    INSERT OR REPLACE INTO model_set_search(rowid, name, description)
    SELECT id, name, description FROM model_set WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_model_set_search_delete AFTER DELETE ON model_set
BEGIN
    DELETE FROM model_set_search WHERE rowid = OLD.id;
END;
-- +goose StatementEnd

CREATE TABLE model_set_rule (
    id                      INTEGER PRIMARY KEY AUTOINCREMENT,
    model_set_id            INTEGER NOT NULL,
    "order"                 INTEGER NOT NULL,
    model_profile_id        INTEGER NOT NULL,
    complexity              INTEGER,
    match_tags              TEXT,

    FOREIGN KEY (model_set_id) REFERENCES model_set(id) ON DELETE CASCADE,
    FOREIGN KEY (model_profile_id) REFERENCES model_profile(id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX idx_model_set_rule_model_set_id ON model_set_rule (model_set_id, "order");

CREATE TABLE mesh (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    name             TEXT NOT NULL,
    description      TEXT,
    tags             TEXT,
    created_at       TIMESTAMP NOT NULL,
    updated_at       TIMESTAMP NOT NULL
);

CREATE UNIQUE INDEX idx_mesh_name ON mesh (name);
CREATE INDEX idx_mesh_sort_name ON mesh (CONCAT(name, ':', CAST(id AS varchar)));
CREATE INDEX idx_mesh_sort_created_at ON mesh (CONCAT(created_at, ':', CAST(id AS varchar)));

CREATE VIRTUAL TABLE mesh_search USING fts5(name, description, content='', contentless_delete=1);

-- +goose StatementBegin
CREATE TRIGGER sync_mesh_search_insert AFTER INSERT ON mesh
BEGIN
    INSERT INTO mesh_search (rowid, name, description)
    SELECT id, name, description FROM mesh WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_mesh_search_update AFTER UPDATE ON mesh
BEGIN
    INSERT OR REPLACE INTO mesh_search(rowid, name, description)
    SELECT id, name, description FROM mesh WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_mesh_search_delete AFTER DELETE ON mesh
BEGIN
    DELETE FROM mesh_search WHERE rowid = OLD.id;
END;
-- +goose StatementEnd

CREATE TABLE mesh_version (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    mesh_id      INTEGER NOT NULL,
    model_set_id INTEGER NOT NULL,
    is_draft     INTEGER NOT NULL,
    ordinal      INTEGER NOT NULL,
    label        TEXT,
    created_at   TIMESTAMP NOT NULL,
    updated_at   TIMESTAMP NOT NULL,

    FOREIGN KEY (mesh_id) REFERENCES mesh(id) ON DELETE CASCADE,
    FOREIGN KEY (model_set_id) REFERENCES model_set(id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX idx_mesh_version_label ON mesh_version (mesh_id, label);
CREATE UNIQUE INDEX idx_mesh_version_ordinal ON mesh_version (mesh_id, ordinal);
CREATE UNIQUE INDEX idx_mesh_version_draft ON mesh_version (mesh_id, is_draft) WHERE is_draft = 1;

-- +goose StatementBegin
CREATE TRIGGER update_mesh_version_set_draft BEFORE UPDATE OF is_draft ON mesh_version WHEN NEW.is_draft = 1
BEGIN
  UPDATE mesh_version SET is_draft = 0, updated_at = datetime('now', 'subsec') WHERE mesh_id = NEW.mesh_id AND is_draft = 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER update_mesh_version_insert_draft BEFORE INSERT ON mesh_version WHEN NEW.is_draft = 1
BEGIN
  UPDATE mesh_version SET is_draft = 0, updated_at = datetime('now', 'subsec') WHERE mesh_id = NEW.mesh_id AND is_draft = 1;
END;
-- +goose StatementEnd

CREATE TABLE agent (
    id                      INTEGER PRIMARY KEY AUTOINCREMENT,
    name                    TEXT NOT NULL,
    description             TEXT,
    tags                    TEXT,
    created_at              TIMESTAMP NOT NULL,
    updated_at              TIMESTAMP NOT NULL
);

CREATE UNIQUE INDEX idx_agent_name ON agent (name);
CREATE INDEX idx_agent_sort_name ON agent (CONCAT(name, ':', CAST(id AS varchar)));
CREATE INDEX idx_agent_sort_created_at ON agent (CONCAT(created_at, ':', CAST(id AS varchar)));

CREATE VIRTUAL TABLE agent_search USING fts5(name, description, content='', contentless_delete=1);

-- +goose StatementBegin
CREATE TRIGGER sync_agent_search_insert AFTER INSERT ON agent
BEGIN
    INSERT INTO agent_search (rowid, name, description)
    SELECT id, name, description FROM agent WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_agent_search_update AFTER UPDATE ON agent
BEGIN
    INSERT OR REPLACE INTO agent_search(rowid, name, description)
    SELECT id, name, description FROM agent WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_agent_search_delete AFTER DELETE ON agent
BEGIN
    DELETE FROM agent_search WHERE rowid = OLD.id;
END;
-- +goose StatementEnd

CREATE TABLE agent_version (
    id                            INTEGER PRIMARY KEY AUTOINCREMENT,
    agent_id                      INTEGER NOT NULL,
    is_latest                     INTEGER NOT NULL,
    ordinal                       INTEGER NOT NULL,
    label                         TEXT,
    identity                      TEXT,
    task_instructions             TEXT NOT NULL,
    model_complexity              INTEGER NOT NULL,
    input_message_type            TEXT NOT NULL,
    created_at                    TIMESTAMP NOT NULL,
    send_thinking_to_user         INTEGER,
    send_messages_to_user         INTEGER,
    ask_questions_to_user         INTEGER,
    preserve_conversation_history INTEGER,

    FOREIGN KEY (agent_id) REFERENCES agent (id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX idx_agent_version_label ON agent_version (agent_id, label);
CREATE UNIQUE INDEX idx_agent_version_ordinal ON agent_version (agent_id, ordinal);
CREATE UNIQUE INDEX idx_agent_version_latest ON agent_version (agent_id, is_latest) WHERE is_latest = 1;

-- +goose StatementBegin
CREATE TRIGGER insert_agent_version_set_latest BEFORE INSERT ON agent_version WHEN NEW.is_latest = 1
BEGIN
  UPDATE agent_version SET is_latest = 0 WHERE agent_id = NEW.agent_id AND is_latest = 1;
END;
-- +goose StatementEnd

CREATE VIRTUAL TABLE agent_version_search USING fts5(ordinal, label, content='', contentless_delete=1);

-- +goose StatementBegin
CREATE TRIGGER sync_agent_version_search_insert AFTER INSERT ON agent_version
BEGIN
    INSERT INTO agent_version_search (rowid, ordinal, label)
    SELECT id, CAST(ordinal AS TEXT), label FROM agent_version WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_agent_version_search_update AFTER UPDATE ON agent_version
BEGIN
    INSERT OR REPLACE INTO agent_version_search(rowid, ordinal, label)
    SELECT id, CAST(ordinal AS TEXT), label FROM agent_version WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_agent_version_search_delete AFTER DELETE ON agent_version
BEGIN
    DELETE FROM agent_version_search WHERE rowid = OLD.id;
END;
-- +goose StatementEnd

CREATE TABLE input (
    id                      INTEGER PRIMARY KEY AUTOINCREMENT,
    mesh_version_id         INTEGER NOT NULL,
    agent_version_id        INTEGER NOT NULL,
    name                    TEXT NOT NULL,
    updated_at              TIMESTAMP NOT NULL,
    created_at              TIMESTAMP NOT NULL,

    FOREIGN KEY (mesh_version_id) REFERENCES mesh_version (id) ON DELETE CASCADE,
    FOREIGN KEY (agent_version_id) REFERENCES agent_version (id)
);

CREATE UNIQUE INDEX idx_input_name ON input (mesh_version_id, name);

CREATE TABLE input_response (
    id                      INTEGER PRIMARY KEY AUTOINCREMENT,
    input_id                INTEGER NOT NULL,
    name                    TEXT NOT NULL,
    description             TEXT NOT NULL,
    message_type            TEXT NOT NULL,
    updated_at              TIMESTAMP NOT NULL,
    created_at              TIMESTAMP NOT NULL,

    CONSTRAINT unique_name_per_input UNIQUE (input_id, name),
    FOREIGN KEY (input_id) REFERENCES input (id) ON DELETE CASCADE
);

CREATE TABLE link (
    id                      INTEGER PRIMARY KEY AUTOINCREMENT,
    mesh_version_id         INTEGER NOT NULL,
    from_agent_version_id   INTEGER NOT NULL,
    to_agent_version_id     INTEGER NOT NULL,
    name                    TEXT NOT NULL,
    description             TEXT,
    transfers_control       INTEGER NOT NULL,
    updated_at              TIMESTAMP NOT NULL,
    created_at              TIMESTAMP NOT NULL,
    stable_id               TEXT NOT NULL DEFAULT (partite_gen_random_id()),

    FOREIGN KEY (mesh_version_id) REFERENCES mesh_version (id) ON DELETE CASCADE,
    FOREIGN KEY (from_agent_version_id) REFERENCES agent_version (id),
    FOREIGN KEY (to_agent_version_id) REFERENCES agent_version (id)
);

CREATE UNIQUE INDEX idx_link_mesh_to_from ON link (mesh_version_id, to_agent_version_id, from_agent_version_id);
CREATE INDEX idx_link_stable_id ON link(stable_id);

-- +goose StatementBegin
CREATE TRIGGER validate_link_insert
BEFORE INSERT ON link
FOR EACH ROW
BEGIN

  -- From agent version must already exist in the mesh either as an input target or as a link target
  SELECT
    CASE
      WHEN (
        SELECT COUNT(*) FROM link l
        WHERE l.to_agent_version_id = NEW.from_agent_version_id
          AND l.mesh_version_id = NEW.mesh_version_id
      ) + (
        SELECT COUNT(*) FROM input i
        WHERE i.agent_version_id = NEW.from_agent_version_id
          AND i.mesh_version_id = NEW.mesh_version_id
      ) = 0 THEN
            RAISE(ABORT, 'chk_unlinked_from_agent_version')
      END;

  -- From and to agent versions must be different agents
  SELECT
    CASE
      WHEN (
        SELECT agent_id FROM agent_version av
        WHERE av.id = NEW.to_agent_version_id
      ) = (
        SELECT agent_id FROM agent_version av
        WHERE av.id = NEW.from_agent_version_id
      ) THEN
            RAISE(ABORT, 'chk_self_link')
      END;

  -- To agent versions must exist
  SELECT
    CASE
      WHEN NOT EXISTS (SELECT * FROM agent_version WHERE id = NEW.to_agent_version_id) THEN
        RAISE(ABORT, 'chk_to_agent_version_not_exist')
      END;
END;
-- +goose StatementEnd

CREATE TABLE link_response (
    id                      INTEGER PRIMARY KEY AUTOINCREMENT,
    link_id                 INTEGER NOT NULL,
    name                    TEXT NOT NULL,
    description             TEXT NOT NULL,
    message_type            TEXT NOT NULL,
    updated_at              TIMESTAMP NOT NULL,
    created_at              TIMESTAMP NOT NULL,

    CONSTRAINT unique_name_per_link UNIQUE (link_id, name),
    FOREIGN KEY (link_id) REFERENCES link (id) on DELETE CASCADE
);

-- +goose StatementBegin
CREATE TRIGGER delete_input_cleanup_links AFTER DELETE ON input
BEGIN
  DELETE FROM link WHERE link.from_agent_version_id = OLD.agent_version_id AND OLD.mesh_version_id = link.mesh_version_id
    AND NOT EXISTS (
      SELECT 1 FROM link l WHERE l.to_agent_version_id = OLD.agent_version_id AND OLD.mesh_version_id = l.mesh_version_id
    )
    AND NOT EXISTS (
      SELECT 1 FROM input i WHERE i.agent_version_id = OLD.agent_version_id AND OLD.mesh_version_id = i.mesh_version_id
    );
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER delete_link_cleanup_links AFTER DELETE ON link
BEGIN
  DELETE FROM link WHERE link.from_agent_version_id = OLD.to_agent_version_id AND OLD.mesh_version_id = link.mesh_version_id
    AND NOT EXISTS (
      SELECT 1 FROM link l WHERE l.to_agent_version_id = OLD.to_agent_version_id AND OLD.mesh_version_id = l.mesh_version_id
    )
    AND NOT EXISTS (
      SELECT 1 FROM input i WHERE i.agent_version_id = OLD.to_agent_version_id AND OLD.mesh_version_id = i.mesh_version_id
    );
END;
-- +goose StatementEnd

CREATE TABLE mcp_connection (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  name       TEXT NOT NULL,
  transport  TEXT NOT NULL,
  created_at TIMESTAMP NOT NULL,
  updated_at TIMESTAMP NOT NULL
);

CREATE UNIQUE INDEX idx_mcp_connection_name ON mcp_connection (name);

CREATE VIRTUAL TABLE mcp_connection_search USING fts5(name, content='', contentless_delete=1);

-- +goose StatementBegin
CREATE TRIGGER sync_mcp_connection_search_insert AFTER INSERT ON mcp_connection
BEGIN
    INSERT INTO mcp_connection_search (rowid, name)
    SELECT id, name FROM mcp_connection WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_mcp_connection_search_update AFTER UPDATE ON mcp_connection
BEGIN
    INSERT OR REPLACE INTO mcp_connection_search(rowid, name)
    SELECT id, name FROM mcp_connection WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_mcp_connection_search_delete AFTER DELETE ON mcp_connection
BEGIN
    DELETE FROM mcp_connection_search WHERE rowid = OLD.id;
END;
-- +goose StatementEnd

CREATE TABLE mcp_connection_http_settings (
  connection_id          INTEGER PRIMARY KEY,
  url                    TEXT NOT NULL,
  authentication_type    INTEGER NOT NULL,

  FOREIGN KEY (connection_id) REFERENCES mcp_connection (id) ON DELETE CASCADE
);

CREATE TABLE mcp_connection_stdio_settings (
  connection_id          INTEGER PRIMARY KEY,
  command                TEXT NOT NULL,
  arguments              TEXT NOT NULL,
  environment            TEXT NOT NULL,

  FOREIGN KEY (connection_id) REFERENCES mcp_connection (id) ON DELETE CASCADE
);

-- +goose StatementBegin
CREATE TRIGGER update_mcp_connection_clear_transport BEFORE UPDATE ON mcp_connection
WHEN NEW.transport <> OLD.transport
BEGIN
  DELETE FROM mcp_connection_http_settings WHERE connection_id = OLD.id;
  DELETE FROM mcp_connection_stdio_settings WHERE connection_id = OLD.id;
END;
-- +goose StatementEnd

CREATE TABLE mcp_connection_oauth_client (
  connection_id          INTEGER PRIMARY KEY,
  client_id              TEXT NOT NULL,
  client_secret          TEXT NOT NULL,
  client_expiry          TIMESTAMP,
  scopes                 TEXT,
  token_url              TEXT NOT NULL,

  FOREIGN KEY (connection_id) REFERENCES mcp_connection (id) ON DELETE CASCADE
);

CREATE TABLE mcp_connection_oauth_tokens (
  connection_id          INTEGER PRIMARY KEY,
  access_token           TEXT NOT NULL,
  refresh_token          TEXT,
  access_token_expiry    TIMESTAMP,

  FOREIGN KEY (connection_id) REFERENCES mcp_connection (id) ON DELETE CASCADE
);

CREATE TABLE mcp_connection_basic_credentials (
  connection_id          INTEGER PRIMARY KEY,
  user                   TEXT NOT NULL,
  password               TEXT NOT NULL,

  FOREIGN KEY (connection_id) REFERENCES mcp_connection (id) ON DELETE CASCADE
);

CREATE TABLE mcp_connection_header_credentials (
  connection_id          INTEGER PRIMARY KEY,
  name                   TEXT NOT NULL,
  value                  TEXT NOT NULL,

  FOREIGN KEY (connection_id) REFERENCES mcp_connection (id) ON DELETE CASCADE
);

-- +goose StatementBegin
CREATE TRIGGER update_mcp_connection_http_settings_clear_authentication BEFORE UPDATE ON mcp_connection_http_settings
WHEN NEW.authentication_type <> OLD.authentication_type
BEGIN
  DELETE FROM mcp_connection_oauth_client WHERE connection_id = OLD.connection_id;
  DELETE FROM mcp_connection_oauth_tokens WHERE connection_id = OLD.connection_id;
  DELETE FROM mcp_connection_basic_credentials WHERE connection_id = OLD.connection_id;
  DELETE FROM mcp_connection_header_credentials WHERE connection_id = OLD.connection_id;
END;
-- +goose StatementEnd

CREATE TABLE mcp_connection_agent_association (
  id                INTEGER PRIMARY KEY AUTOINCREMENT,
  agent_version_id  INTEGER NOT NULL,
  mcp_connection_id INTEGER NOT NULL,
  created_at        TIMESTAMP NOT NULL,
  tool_filter       TEXT,

  FOREIGN KEY (agent_version_id) REFERENCES agent_version (id) ON DELETE CASCADE,
  FOREIGN KEY (mcp_connection_id) REFERENCES mcp_connection (id) ON DELETE RESTRICT
);

-- +goose StatementBegin
CREATE TRIGGER insert_agent_version_copy_mcp_connections AFTER INSERT ON agent_version WHEN NEW.is_latest = 1
BEGIN
  INSERT INTO mcp_connection_agent_association (
    agent_version_id,
    mcp_connection_id,
    tool_filter,
    created_at
  ) SELECT
    NEW.id,
    mcp_connection_id,
    tool_filter,
    datetime('now', 'subsec')
  FROM mcp_connection_agent_association WHERE agent_version_id = (SELECT id FROM agent_version WHERE agent_id = NEW.agent_id AND is_latest = 0 ORDER BY ordinal DESC LIMIT 1);
END;
-- +goose StatementEnd

CREATE TABLE memory_slot (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    agent_version_id INTEGER,
    name             TEXT NOT NULL,
    scope            INTEGER NOT NULL,
    description      TEXT NOT NULL,
    memory_type      TEXT NOT NULL,
    can_read         TEXT,
    can_write        TEXT,
    created_at       TIMESTAMP NOT NULL,
    updated_at       TIMESTAMP NOT NULL,
    FOREIGN KEY (agent_version_id) REFERENCES agent_version (id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX idx_memory_slot_agent_version_name ON memory_slot (agent_version_id, name);

-- +goose StatementBegin
CREATE TRIGGER insert_agent_version_copy_memory_slots AFTER INSERT ON agent_version WHEN NEW.is_latest = 1
BEGIN
  INSERT INTO memory_slot (
    agent_version_id,
    name,
    scope,
    description,
    memory_type,
    can_read,
    can_write,
    created_at,
    updated_at
  ) SELECT
    NEW.id,
    name,
    scope,
    description,
    memory_type,
    can_read,
    can_write,
    datetime('now', 'subsec'),
    datetime('now', 'subsec')
  FROM memory_slot WHERE agent_version_id = (SELECT id FROM agent_version WHERE agent_id = NEW.agent_id AND is_latest = 0 ORDER BY ordinal DESC LIMIT 1);
END;
-- +goose StatementEnd

CREATE TABLE api_key (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    name            TEXT NOT NULL,
    description     TEXT,
    kid             TEXT NOT NULL,
    secret_hash     BLOB NOT NULL,
    scopes          TEXT NOT NULL,
    created_at      TIMESTAMP NOT NULL,
    updated_at      TIMESTAMP NOT NULL
);

CREATE UNIQUE INDEX idx_api_key_kid ON api_key (kid);
CREATE UNIQUE INDEX idx_api_key_name ON api_key (name);

CREATE VIRTUAL TABLE api_key_search USING fts5(name, description, content='', contentless_delete=1);

-- +goose StatementBegin
CREATE TRIGGER sync_api_key_search_insert AFTER INSERT ON api_key
BEGIN
    INSERT INTO api_key_search (rowid, name, description)
    SELECT id, name, description FROM api_key WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_api_key_search_update AFTER UPDATE ON api_key
BEGIN
    INSERT OR REPLACE INTO api_key_search(rowid, name, description)
    SELECT id, name, description FROM api_key WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_api_key_search_delete AFTER DELETE ON api_key
BEGIN
    DELETE FROM api_key_search WHERE rowid = OLD.id;
END;
-- +goose StatementEnd

CREATE TABLE webhook_destination (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    name                TEXT NOT NULL,
    description         TEXT,
    external_id         TEXT NOT NULL,
    mesh_id             INTEGER NOT NULL,
    mesh_version_label  TEXT,
    input_name          TEXT NOT NULL,
    created_at          TIMESTAMP NOT NULL,
    updated_at          TIMESTAMP NOT NULL,

    FOREIGN KEY (mesh_id) REFERENCES mesh (id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX idx_webhook_destination_external_id ON webhook_destination (external_id);
CREATE UNIQUE INDEX idx_webhook_destination_name ON webhook_destination (name);
CREATE INDEX idx_webhook_destination_mesh_id ON webhook_destination (mesh_id);

CREATE VIRTUAL TABLE webhook_destination_search USING fts5(name, description, content='', contentless_delete=1);

-- +goose StatementBegin
CREATE TRIGGER sync_webhook_destination_search_insert AFTER INSERT ON webhook_destination
BEGIN
    INSERT INTO webhook_destination_search (rowid, name, description)
    SELECT id, name, description FROM webhook_destination WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_webhook_destination_search_update AFTER UPDATE ON webhook_destination
BEGIN
    INSERT OR REPLACE INTO webhook_destination_search(rowid, name, description)
    SELECT id, name, description FROM webhook_destination WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_webhook_destination_search_delete AFTER DELETE ON webhook_destination
BEGIN
    DELETE FROM webhook_destination_search WHERE rowid = OLD.id;
END;
-- +goose StatementEnd

CREATE TABLE webhook_handler (
    id                     INTEGER PRIMARY KEY AUTOINCREMENT,
    webhook_destination_id INTEGER NOT NULL,
    type                   TEXT NOT NULL,
    code                   BLOB NOT NULL,
    config                 TEXT,
    created_at             TIMESTAMP NOT NULL,
    updated_at             TIMESTAMP NOT NULL,

    FOREIGN KEY (webhook_destination_id) REFERENCES webhook_destination (id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX idx_webhook_handler_webhook_destination_id ON webhook_handler (webhook_destination_id);

-- A ParticleArtifact is an uploaded .particle tarball. Opaque blob with
-- parsed manifest metadata. Multiple artifacts can be stored; not all are
-- attached to an installed_particle. Orphans are GC'd periodically.
CREATE TABLE particle_artifact (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    name            TEXT NOT NULL,
    version         TEXT NOT NULL,
    manifest_json   BLOB NOT NULL,
    artifact_bytes  BLOB NOT NULL,
    created_at      TIMESTAMP NOT NULL
);

-- An InstalledParticle is a user-controlled install. Its identity is a
-- user-chosen unique name, decoupled from any author-supplied version. It
-- references the artifact it's currently running, plus persistent state
-- (credentials + KV are joined via installed_particle_id).
CREATE TABLE installed_particle (
    id                            INTEGER PRIMARY KEY AUTOINCREMENT,
    name                          TEXT NOT NULL,
    active_artifact_id            INTEGER NOT NULL,
    -- The capabilities block (NOT including credentials) of active_artifact
    -- as it was when last accepted. Used by replacementRequirements to
    -- detect adds the user hasn't yet seen.
    accepted_capabilities_json    BLOB NOT NULL,
    created_at                    TIMESTAMP NOT NULL,
    updated_at                    TIMESTAMP NOT NULL,
    FOREIGN KEY (active_artifact_id) REFERENCES particle_artifact (id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX idx_installed_particle_name ON installed_particle (name);

CREATE VIRTUAL TABLE installed_particle_search USING fts5(name, content='', contentless_delete=1);

-- +goose StatementBegin
CREATE TRIGGER sync_installed_particle_search_insert AFTER INSERT ON installed_particle
BEGIN
    INSERT INTO installed_particle_search (rowid, name)
    SELECT id, name FROM installed_particle WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_installed_particle_search_update AFTER UPDATE ON installed_particle
BEGIN
    INSERT OR REPLACE INTO installed_particle_search(rowid, name)
    SELECT id, name FROM installed_particle WHERE id = NEW.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER sync_installed_particle_search_delete AFTER DELETE ON installed_particle
BEGIN
    DELETE FROM installed_particle_search WHERE rowid = OLD.id;
END;
-- +goose StatementEnd

-- A particle install can declare multiple named credentials in its
-- manifest (e.g. "github", "openai"), each configured to one method (e.g.
-- "pat", "oauth"). The synthetic id is the row's stable identity; the
-- business key (installed_particle_id, name) is enforced via UNIQUE and is
-- what the runtime looks up by.
CREATE TABLE particle_credential (
    id                       INTEGER PRIMARY KEY AUTOINCREMENT,
    installed_particle_id    INTEGER NOT NULL,
    name                     TEXT NOT NULL,
    method_name              TEXT NOT NULL,
    metadata_json            BLOB NOT NULL,
    created_at               TIMESTAMP NOT NULL,
    updated_at               TIMESTAMP NOT NULL,
    UNIQUE (installed_particle_id, name),
    FOREIGN KEY (installed_particle_id) REFERENCES installed_particle (id) ON DELETE CASCADE
);

-- Secrets are independently versioned per credential. FK on
-- (installed_particle_id, name) cascades from the credential row's UK so
-- secrets disappear when the credential is removed or the install is
-- deleted.
CREATE TABLE particle_credential_secret (
    id                       INTEGER PRIMARY KEY AUTOINCREMENT,
    installed_particle_id    INTEGER NOT NULL,
    name                     TEXT NOT NULL,
    role                     TEXT NOT NULL,
    value                    BLOB NOT NULL,
    created_at               TIMESTAMP NOT NULL,
    updated_at               TIMESTAMP NOT NULL,
    UNIQUE (installed_particle_id, name, role),
    FOREIGN KEY (installed_particle_id, name)
        REFERENCES particle_credential (installed_particle_id, name) ON DELETE CASCADE
);

-- Agent associations. ON DELETE RESTRICT for installed_particle_id mirrors
-- mcp_connection_agent_association: an install wired to one or more agents
-- can't be deleted out from under them; the user removes the associations
-- first. Agent version deletion cascades — the association is meaningless
-- once the version is gone.
CREATE TABLE particle_agent_association (
    id                       INTEGER PRIMARY KEY AUTOINCREMENT,
    agent_version_id         INTEGER NOT NULL,
    installed_particle_id    INTEGER NOT NULL,
    tool_filter              TEXT,
    kv_scope                 INTEGER NOT NULL,
    created_at               TIMESTAMP NOT NULL,
    updated_at               TIMESTAMP NOT NULL,
    FOREIGN KEY (agent_version_id) REFERENCES agent_version (id) ON DELETE CASCADE,
    FOREIGN KEY (installed_particle_id) REFERENCES installed_particle (id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX idx_particle_agent_association_unique ON particle_agent_association (agent_version_id, installed_particle_id);

-- Copy particle_agent_association rows from the previous is_latest=0
-- version when a new agent_version is inserted, mirroring
-- insert_agent_version_copy_mcp_connections. tool_filter and kv_scope are
-- preserved so an UpdateAgent that doesn't touch particles leaves them
-- intact on the new version.
-- +goose StatementBegin
CREATE TRIGGER insert_agent_version_copy_particle_associations
AFTER INSERT ON agent_version WHEN NEW.is_latest = 1
BEGIN
  INSERT INTO particle_agent_association (
    agent_version_id,
    installed_particle_id,
    tool_filter,
    kv_scope,
    created_at,
    updated_at
  ) SELECT
    NEW.id,
    installed_particle_id,
    tool_filter,
    kv_scope,
    datetime('now', 'subsec'),
    datetime('now', 'subsec')
  FROM particle_agent_association
  WHERE agent_version_id = (
    SELECT id FROM agent_version
    WHERE agent_id = NEW.agent_id AND is_latest = 0
    ORDER BY ordinal DESC LIMIT 1
  );
END;
-- +goose StatementEnd

-- A TaskDefinition represents a configurable task an agent can send to the
-- user. Each definition carries an input schema (what the agent fills in when
-- invoking it as a tool) and an output schema (what the user fills in when
-- completing it). One task definition is reusable across agents and meshes
-- via task_agent_association rows.
CREATE TABLE task_definition (
    id                       INTEGER PRIMARY KEY AUTOINCREMENT,
    name                     TEXT NOT NULL,
    description              TEXT NOT NULL,
    input_message_type       TEXT NOT NULL,
    output_message_type      TEXT NOT NULL,
    created_at               TIMESTAMP NOT NULL,
    updated_at               TIMESTAMP NOT NULL
);

CREATE UNIQUE INDEX idx_task_definition_name ON task_definition (name);

-- Agent associations. ON DELETE RESTRICT for task_definition_id:
-- a task definition wired to one or more agents can't be
-- deleted out from under them; the user removes the associations first.
CREATE TABLE task_agent_association (
    id                       INTEGER PRIMARY KEY AUTOINCREMENT,
    agent_version_id         INTEGER NOT NULL,
    task_definition_id       INTEGER NOT NULL,
    created_at               TIMESTAMP NOT NULL,
    updated_at               TIMESTAMP NOT NULL,
    FOREIGN KEY (agent_version_id) REFERENCES agent_version (id) ON DELETE CASCADE,
    FOREIGN KEY (task_definition_id) REFERENCES task_definition (id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX idx_task_agent_association_unique ON task_agent_association (agent_version_id, task_definition_id);

-- +goose StatementBegin
CREATE TRIGGER insert_agent_version_copy_task_associations
AFTER INSERT ON agent_version WHEN NEW.is_latest = 1
BEGIN
  INSERT INTO task_agent_association (
    agent_version_id,
    task_definition_id,
    created_at,
    updated_at
  ) SELECT
    NEW.id,
    task_definition_id,
    datetime('now', 'subsec'),
    datetime('now', 'subsec')
  FROM task_agent_association
  WHERE agent_version_id = (
    SELECT id FROM agent_version
    WHERE agent_id = NEW.agent_id AND is_latest = 0
    ORDER BY ordinal DESC LIMIT 1
  );
END;
-- +goose StatementEnd

-- The built-in client tasks.
INSERT INTO task_definition (
    name,
    description,
    input_message_type,
    output_message_type,
    created_at,
    updated_at
) VALUES (
    'ask_question',
    'Ask a question to the user. Make sure to use this tool when you need to gather additional information from the user since merely asking the question will not present a dialog to the user allowing them to respond.',
    '{"type":"object","properties":{"question":{"type":"string","description":"The question to ask the user"}},"required":["question"]}',
    '{"type":"object","properties":{"answer":{"type":"string","description":"The user''s response to the question"}},"required":["answer"]}',
    datetime('now', 'subsec'),
    datetime('now', 'subsec')
), (
    'pick_one',
    'Ask the user to choose exactly one option from a provided list.',
    '{"type":"object","properties":{"question":{"type":"string","description":"The question or prompt to show the user"},"options":{"type":"array","items":{"type":"string"},"description":"The list of options the user chooses from"}},"required":["question","options"]}',
    '{"type":"object","properties":{"selected":{"type":"string","description":"The option the user selected"}},"required":["selected"]}',
    datetime('now', 'subsec'),
    datetime('now', 'subsec')
), (
    'multi_select',
    'Ask the user to choose one or more options from a provided list.',
    '{"type":"object","properties":{"question":{"type":"string","description":"The question or prompt to show the user"},"options":{"type":"array","items":{"type":"string"},"description":"The list of options the user chooses from"}},"required":["question","options"]}',
    '{"type":"object","properties":{"selected":{"type":"array","items":{"type":"string"},"description":"The options the user selected"}},"required":["selected"]}',
    datetime('now', 'subsec'),
    datetime('now', 'subsec')
), (
    'confirmation',
    'Ask the user to confirm or reject an action before proceeding. Use this when you need explicit user approval.',
    '{"type":"object","properties":{"question":{"type":"string","description":"What the user is being asked to confirm"}},"required":["question"]}',
    '{"type":"object","properties":{"confirmed":{"type":"boolean","description":"True if the user confirmed, false if they rejected"}},"required":["confirmed"]}',
    datetime('now', 'subsec'),
    datetime('now', 'subsec')
);

-- +goose Down
DROP TABLE IF EXISTS task_agent_association;
DROP TABLE IF EXISTS task_definition;
DROP TABLE IF EXISTS particle_agent_association;
DROP TABLE IF EXISTS particle_credential_secret;
DROP TABLE IF EXISTS particle_credential;
DROP TABLE IF EXISTS installed_particle_search;
DROP TABLE IF EXISTS installed_particle;
DROP TABLE IF EXISTS particle_artifact;
DROP TABLE IF EXISTS webhook_handler;
DROP TABLE IF EXISTS webhook_destination_search;
DROP TABLE IF EXISTS webhook_destination;
DROP TABLE IF EXISTS api_key_search;
DROP TABLE IF EXISTS api_key;
DROP TABLE IF EXISTS memory_slot;
DROP TABLE IF EXISTS mcp_connection_agent_association;
DROP TABLE IF EXISTS mcp_connection_header_credentials;
DROP TABLE IF EXISTS mcp_connection_basic_credentials;
DROP TABLE IF EXISTS mcp_connection_oauth_tokens;
DROP TABLE IF EXISTS mcp_connection_oauth_client;
DROP TABLE IF EXISTS mcp_connection_stdio_settings;
DROP TABLE IF EXISTS mcp_connection_http_settings;
DROP TABLE IF EXISTS mcp_connection_search;
DROP TABLE IF EXISTS mcp_connection;
DROP TABLE IF EXISTS link_response;
DROP TABLE IF EXISTS link;
DROP TABLE IF EXISTS input_response;
DROP TABLE IF EXISTS input;
DROP TABLE IF EXISTS agent_version_search;
DROP TABLE IF EXISTS agent_version;
DROP TABLE IF EXISTS agent_search;
DROP TABLE IF EXISTS agent;
DROP TABLE IF EXISTS mesh_version;
DROP TABLE IF EXISTS mesh_search;
DROP TABLE IF EXISTS mesh;
DROP TABLE IF EXISTS model_set_rule;
DROP TABLE IF EXISTS model_set_search;
DROP TABLE IF EXISTS model_set;
DROP TABLE IF EXISTS model_profile_search;
DROP VIEW IF EXISTS model_profile_search_view;
DROP TABLE IF EXISTS model_profile;
DROP TABLE IF EXISTS model_provider_search;
DROP TABLE IF EXISTS model_provider;
