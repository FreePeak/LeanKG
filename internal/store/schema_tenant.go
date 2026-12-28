package store

import (
	"context"
	"fmt"
)

// tenantMigrationBlocks is migration 21: the shared-store layout. Every table
// that holds project-owned rows gains project_id and the uniqueness
// constraints that used to be global become per project. SQLite cannot ALTER
// a constraint, so the keyed tables are rebuilt (rename, create, copy, drop) —
// ids are copied verbatim so elements_fts rowids stay joined, and the
// knowledge_fts triggers are dropped before the rebuild and recreated after.
// Rows written before this migration keep project_id ” until the project
// that opens the file adopts them (Store.adoptLegacyRows).
//
// A block runs only when its table exists: synthetic upgrade-test schemas can
// have recorded early migrations without their tables, and a real store has
// them all. The append-only tables (embed_runs, context_metrics) only gain
// the column when it is missing.
type tenantMigrationBlock struct {
	table     string
	addColumn bool
	ddl       string
}

var tenantMigrationBlocks = []tenantMigrationBlock{
	{"code_elements", false, `
-- code_elements: UNIQUE(qualified_name) -> UNIQUE(project_id, qualified_name).
ALTER TABLE code_elements RENAME TO code_elements_old;
CREATE TABLE code_elements (
	id                INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id        TEXT NOT NULL DEFAULT '',
	qualified_name    TEXT NOT NULL,
	element_type      TEXT NOT NULL,
	name              TEXT NOT NULL,
	file_path         TEXT NOT NULL,
	line_start        INTEGER NOT NULL,
	line_end          INTEGER NOT NULL,
	language          TEXT NOT NULL,
	parent_qualified  TEXT,
	content           TEXT NOT NULL DEFAULT '',
	metadata          TEXT NOT NULL DEFAULT '{}',
	UNIQUE (project_id, qualified_name)
);
INSERT INTO code_elements (id, project_id, qualified_name, element_type, name, file_path, line_start, line_end, language, parent_qualified, content, metadata)
	SELECT id, '', qualified_name, element_type, name, file_path, line_start, line_end, language, parent_qualified, content, metadata FROM code_elements_old;
DROP TABLE code_elements_old;
CREATE INDEX idx_code_elements_file ON code_elements (project_id, file_path);
CREATE INDEX idx_code_elements_name ON code_elements (name COLLATE NOCASE);
CREATE INDEX idx_code_elements_qname ON code_elements (qualified_name COLLATE NOCASE);
CREATE INDEX idx_code_elements_project ON code_elements (project_id);
`},
	{"relationships", false, `
-- relationships: UNIQUE(source, target, rel_type) adds project_id.
ALTER TABLE relationships RENAME TO relationships_old;
CREATE TABLE relationships (
	id                INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id        TEXT NOT NULL DEFAULT '',
	source_qualified  TEXT NOT NULL,
	target_qualified  TEXT NOT NULL,
	rel_type          TEXT NOT NULL,
	confidence        REAL NOT NULL DEFAULT 1.0,
	metadata          TEXT NOT NULL DEFAULT '{}',
	UNIQUE (project_id, source_qualified, target_qualified, rel_type)
);
INSERT INTO relationships (id, project_id, source_qualified, target_qualified, rel_type, confidence, metadata)
	SELECT id, '', source_qualified, target_qualified, rel_type, confidence, metadata FROM relationships_old;
DROP TABLE relationships_old;
CREATE INDEX idx_relationships_source ON relationships (project_id, source_qualified);
CREATE INDEX idx_relationships_target ON relationships (project_id, target_qualified);
CREATE INDEX idx_relationships_type ON relationships (rel_type);
`},
	{"code_files", false, `
-- code_files: PRIMARY KEY(path) -> PRIMARY KEY(project_id, path).
ALTER TABLE code_files RENAME TO code_files_old;
CREATE TABLE code_files (
	project_id   TEXT NOT NULL DEFAULT '',
	path         TEXT NOT NULL,
	size         INTEGER NOT NULL,
	mtime_ns     INTEGER NOT NULL,
	content_hash TEXT NOT NULL,
	indexed_at   TEXT NOT NULL,
	PRIMARY KEY (project_id, path)
);
INSERT INTO code_files (project_id, path, size, mtime_ns, content_hash, indexed_at)
	SELECT '', path, size, mtime_ns, content_hash, indexed_at FROM code_files_old;
DROP TABLE code_files_old;
`},
	{"emb_stamp", false, `
-- emb_stamp: PRIMARY KEY(model_id) -> PRIMARY KEY(project_id, model_id).
ALTER TABLE emb_stamp RENAME TO emb_stamp_old;
CREATE TABLE emb_stamp (
	project_id      TEXT NOT NULL DEFAULT '',
	model_id        TEXT NOT NULL,
	revision        TEXT NOT NULL,
	dimensions      INTEGER NOT NULL,
	distance        TEXT NOT NULL,
	provider        TEXT NOT NULL,
	chunker_version INTEGER NOT NULL DEFAULT 0,
	query_prefix    TEXT NOT NULL DEFAULT '',
	document_prefix TEXT NOT NULL DEFAULT '',
	text_cap        INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (project_id, model_id)
);
INSERT INTO emb_stamp (project_id, model_id, revision, dimensions, distance, provider, chunker_version, query_prefix, document_prefix, text_cap)
	SELECT '', model_id, revision, dimensions, distance, provider, chunker_version, query_prefix, document_prefix, text_cap FROM emb_stamp_old;
DROP TABLE emb_stamp_old;
`},
	{"embedding_state", false, `
-- embedding_state: PRIMARY KEY gains project_id.
ALTER TABLE embedding_state RENAME TO embedding_state_old;
CREATE TABLE embedding_state (
	project_id     TEXT NOT NULL DEFAULT '',
	model_id       TEXT NOT NULL,
	qualified_name TEXT NOT NULL,
	content_hash   TEXT NOT NULL,
	state          TEXT NOT NULL,
	embedded_at    TEXT,
	PRIMARY KEY (project_id, model_id, qualified_name)
);
INSERT INTO embedding_state (project_id, model_id, qualified_name, content_hash, state, embedded_at)
	SELECT '', model_id, qualified_name, content_hash, state, embedded_at FROM embedding_state_old;
DROP TABLE embedding_state_old;
`},
	{"embedding_vectors", false, `
-- embedding_vectors: PRIMARY KEY gains project_id.
ALTER TABLE embedding_vectors RENAME TO embedding_vectors_old;
CREATE TABLE embedding_vectors (
	project_id     TEXT NOT NULL DEFAULT '',
	model_id       TEXT NOT NULL,
	qualified_name TEXT NOT NULL,
	vec            BLOB NOT NULL,
	PRIMARY KEY (project_id, model_id, qualified_name)
);
INSERT INTO embedding_vectors (project_id, model_id, qualified_name, vec)
	SELECT '', model_id, qualified_name, vec FROM embedding_vectors_old;
DROP TABLE embedding_vectors_old;
`},
	{"embed_runs", true, `
ALTER TABLE embed_runs ADD COLUMN project_id TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_embed_runs_project ON embed_runs (project_id, model_id, id);
`},
	{"context_metrics", true, `
ALTER TABLE context_metrics ADD COLUMN project_id TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_context_metrics_project ON context_metrics (project_id, timestamp);
`},
	{"write_watermark", false, `
-- write_watermark: one row per project.
ALTER TABLE write_watermark RENAME TO write_watermark_old;
CREATE TABLE write_watermark (
	project_id TEXT PRIMARY KEY,
	seq        INTEGER NOT NULL,
	at         INTEGER NOT NULL
);
INSERT INTO write_watermark (project_id, seq, at)
	SELECT '', seq, at FROM write_watermark_old;
DROP TABLE write_watermark_old;
`},
	{"kv", false, `
-- kv: PRIMARY KEY(key) -> PRIMARY KEY(project_id, key).
ALTER TABLE kv RENAME TO kv_old;
CREATE TABLE kv (
	project_id TEXT NOT NULL DEFAULT '',
	key        TEXT NOT NULL,
	value      TEXT NOT NULL,
	PRIMARY KEY (project_id, key)
);
INSERT INTO kv (project_id, key, value)
	SELECT '', key, value FROM kv_old;
DROP TABLE kv_old;
`},
	{"file_summaries", false, `
-- file_summaries: PRIMARY KEY(path) -> PRIMARY KEY(project_id, path).
ALTER TABLE file_summaries RENAME TO file_summaries_old;
CREATE TABLE file_summaries (
	project_id   TEXT NOT NULL DEFAULT '',
	path         TEXT NOT NULL,
	content_hash TEXT NOT NULL,
	model        TEXT NOT NULL,
	summary      TEXT NOT NULL,
	updated_at   TEXT NOT NULL,
	PRIMARY KEY (project_id, path)
);
INSERT INTO file_summaries (project_id, path, content_hash, model, summary, updated_at)
	SELECT '', path, content_hash, model, summary, updated_at FROM file_summaries_old;
DROP TABLE file_summaries_old;
`},
	{"knowledge_entries", false, `
-- knowledge_entries: PRIMARY KEY(id) gains project_id. The FTS triggers
-- reference the table, so they are dropped before the rename and rebuilt
-- after it; knowledge_fts rows keep their entry_id and rowid.
DROP TRIGGER IF EXISTS knowledge_fts_insert;
DROP TRIGGER IF EXISTS knowledge_fts_update;
DROP TRIGGER IF EXISTS knowledge_fts_delete;
ALTER TABLE knowledge_entries RENAME TO knowledge_entries_old;
CREATE TABLE knowledge_entries (
	project_id        TEXT NOT NULL DEFAULT '',
	id                TEXT NOT NULL,
	knowledge_type    TEXT NOT NULL DEFAULT 'general',
	title             TEXT NOT NULL,
	content           TEXT NOT NULL,
	element_qualified TEXT,
	user_story_id     TEXT,
	feature_id        TEXT,
	tags              TEXT NOT NULL DEFAULT '',
	environment       TEXT NOT NULL DEFAULT 'local',
	branch            TEXT,
	author            TEXT NOT NULL,
	created_at        INTEGER NOT NULL,
	updated_at        INTEGER NOT NULL,
	PRIMARY KEY (project_id, id)
);
INSERT INTO knowledge_entries (rowid, project_id, id, knowledge_type, title, content, element_qualified, user_story_id, feature_id, tags, environment, branch, author, created_at, updated_at)
	SELECT rowid, '', id, knowledge_type, title, content, element_qualified, user_story_id, feature_id, tags, environment, branch, author, created_at, updated_at FROM knowledge_entries_old;
DROP TABLE knowledge_entries_old;
CREATE INDEX idx_knowledge_element ON knowledge_entries (element_qualified);
CREATE INDEX idx_knowledge_feature ON knowledge_entries (feature_id);
CREATE INDEX idx_knowledge_type ON knowledge_entries (knowledge_type);
CREATE INDEX idx_knowledge_env ON knowledge_entries (environment, updated_at);
CREATE INDEX idx_knowledge_project ON knowledge_entries (project_id, updated_at);
CREATE TRIGGER knowledge_fts_insert AFTER INSERT ON knowledge_entries BEGIN
	INSERT INTO knowledge_fts (rowid, entry_id, title, content) VALUES (new.rowid, new.id, new.title, new.content);
END;
CREATE TRIGGER knowledge_fts_update AFTER UPDATE ON knowledge_entries BEGIN
	DELETE FROM knowledge_fts WHERE rowid = old.rowid;
	INSERT INTO knowledge_fts (rowid, entry_id, title, content) VALUES (new.rowid, new.id, new.title, new.content);
END;
CREATE TRIGGER knowledge_fts_delete AFTER DELETE ON knowledge_entries BEGIN
	DELETE FROM knowledge_fts WHERE rowid = old.rowid;
END;
`},
	{"incidents", false, `
-- incidents: PRIMARY KEY(id) gains project_id.
ALTER TABLE incidents RENAME TO incidents_old;
CREATE TABLE incidents (
	project_id        TEXT NOT NULL DEFAULT '',
	id                TEXT NOT NULL,
	env               TEXT NOT NULL DEFAULT 'local',
	title             TEXT NOT NULL,
	severity          TEXT NOT NULL,
	occurred_at       INTEGER NOT NULL,
	resolved_at       INTEGER,
	root_cause        TEXT NOT NULL,
	resolution        TEXT NOT NULL,
	affected_services TEXT NOT NULL DEFAULT '[]',
	trigger_pattern   TEXT,
	prevention        TEXT,
	tags              TEXT NOT NULL DEFAULT '[]',
	author            TEXT NOT NULL,
	linked_ticket     TEXT,
	PRIMARY KEY (project_id, id)
);
INSERT INTO incidents (project_id, id, env, title, severity, occurred_at, resolved_at, root_cause, resolution, affected_services, trigger_pattern, prevention, tags, author, linked_ticket)
	SELECT '', id, env, title, severity, occurred_at, resolved_at, root_cause, resolution, affected_services, trigger_pattern, prevention, tags, author, linked_ticket FROM incidents_old;
DROP TABLE incidents_old;
CREATE INDEX idx_incidents_env ON incidents (env);
CREATE INDEX idx_incidents_occurred ON incidents (occurred_at);
CREATE INDEX idx_incidents_project ON incidents (project_id, occurred_at);
`},
	{"service_metadata", false, `
-- service_metadata: PRIMARY KEY(service_name, env) gains project_id.
ALTER TABLE service_metadata RENAME TO service_metadata_old;
CREATE TABLE service_metadata (
	project_id      TEXT NOT NULL DEFAULT '',
	service_name    TEXT NOT NULL,
	env             TEXT NOT NULL DEFAULT 'local',
	team            TEXT,
	on_call         TEXT,
	repo_url        TEXT,
	language        TEXT,
	health_endpoint TEXT,
	slo_p99_ms      INTEGER,
	incident_count  INTEGER NOT NULL DEFAULT 0,
	last_incident   INTEGER,
	tags            TEXT NOT NULL DEFAULT '',
	version         TEXT,
	deploy_envs     TEXT NOT NULL DEFAULT '',
	created_at      INTEGER NOT NULL,
	updated_at      INTEGER NOT NULL,
	PRIMARY KEY (project_id, service_name, env)
);
INSERT INTO service_metadata (project_id, service_name, env, team, on_call, repo_url, language, health_endpoint, slo_p99_ms, incident_count, last_incident, tags, version, deploy_envs, created_at, updated_at)
	SELECT '', service_name, env, team, on_call, repo_url, language, health_endpoint, slo_p99_ms, incident_count, last_incident, tags, version, deploy_envs, created_at, updated_at FROM service_metadata_old;
DROP TABLE service_metadata_old;
`},
	{"env_snapshots", false, `
-- env_snapshots: PRIMARY KEY(env, qualified_name) gains project_id.
ALTER TABLE env_snapshots RENAME TO env_snapshots_old;
CREATE TABLE env_snapshots (
	project_id     TEXT NOT NULL DEFAULT '',
	env            TEXT NOT NULL,
	qualified_name TEXT NOT NULL,
	element_type   TEXT NOT NULL DEFAULT '',
	name           TEXT NOT NULL DEFAULT '',
	file_path      TEXT NOT NULL DEFAULT '',
	metadata       TEXT NOT NULL DEFAULT '{}',
	captured_at    INTEGER NOT NULL,
	PRIMARY KEY (project_id, env, qualified_name)
);
INSERT INTO env_snapshots (project_id, env, qualified_name, element_type, name, file_path, metadata, captured_at)
	SELECT '', env, qualified_name, element_type, name, file_path, metadata, captured_at FROM env_snapshots_old;
DROP TABLE env_snapshots_old;
CREATE INDEX idx_env_snapshots_qn ON env_snapshots (qualified_name);
`},
}

// applyTenantMigration runs the blocks for the tables present in the store,
// skipping append-only tables that already carry project_id.
func applyTenantMigration(ctx context.Context, tx migrationConn) error {
	rows, err := tx.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		return err
	}
	present := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		present[name] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, b := range tenantMigrationBlocks {
		if !present[b.table] {
			continue
		}
		if b.addColumn {
			var n int
			if err := tx.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM pragma_table_info('%s') WHERE name = 'project_id'`, b.table)).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				continue
			}
		}
		if _, err := tx.ExecContext(ctx, b.ddl); err != nil {
			return fmt.Errorf("%s: %w", b.table, err)
		}
	}
	return nil
}

// migrationAppliers are migrations whose DDL runs through Go (migration 21
// adapts to whichever tables a store actually has).
var migrationAppliers = map[int]func(context.Context, migrationConn) error{
	21:               applyTenantMigration,
	22:               applyTypeIndex,
	25:               applyCompactGraph,
	relationsVersion: applyRelationsPerFile,
	gitTextVersion:   applyGitText,
}

// applyTypeIndex indexes the element types of a project, so the Go type
// declarations can be read on their own to follow embedding. A store without
// the elements table has nothing to index.
func applyTypeIndex(ctx context.Context, tx migrationConn) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'code_elements'`).Scan(&n); err != nil || n == 0 {
		return err
	}
	_, err := tx.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS idx_code_elements_type ON code_elements (project_id, element_type)`)
	return err
}

func init() {
	migrations = append(migrations, migration{version: 21, name: "shared-store-tenant", ddl: ""})
	migrations = append(migrations, migration{version: 22, name: "element-type-index", ddl: ""})
	migrations = append(migrations, migration{version: 23, name: "go-uses", ddl: goUsesDDL})
	// 25: the compact graph (graph.go). 24 dropped indexes of the tables it
	// replaces and was never released.
	migrations = append(migrations, migration{version: 25, name: "compact-graph", ddl: ""})
	migrations = append(migrations, migration{version: relationsVersion, name: "relations-per-file", ddl: ""})
	migrations = append(migrations, migration{version: gitTextVersion, name: "git-text", ddl: ""})
}
