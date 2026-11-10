// SQLite v35 binds an inert pending intent to one explicitly prepared local Run.
pub(super) const MIGRATE_V34_TO_V35_SQL: &str = r"CREATE TABLE intent_run_bindings (
  intent_id TEXT NOT NULL PRIMARY KEY
    CHECK(typeof(intent_id) = 'text' AND length(CAST(intent_id AS BLOB)) BETWEEN 1 AND 128),
  issuer TEXT NOT NULL
    CHECK(typeof(issuer) = 'text' AND length(CAST(issuer AS BLOB)) BETWEEN 1 AND 2048),
  subject TEXT NOT NULL
    CHECK(typeof(subject) = 'text' AND length(CAST(subject AS BLOB)) BETWEEN 1 AND 255),
  tenant_id TEXT NOT NULL
    CHECK(typeof(tenant_id) = 'text' AND length(CAST(tenant_id AS BLOB)) BETWEEN 1 AND 256),
  run_id TEXT NOT NULL UNIQUE REFERENCES runs(id) ON DELETE RESTRICT
    CHECK(typeof(run_id) = 'text' AND length(CAST(run_id AS BLOB)) BETWEEN 1 AND 128),
  project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE RESTRICT
    CHECK(typeof(project_id) = 'text' AND length(CAST(project_id AS BLOB)) BETWEEN 1 AND 128),
  profile_id TEXT NOT NULL
    CHECK(typeof(profile_id) = 'text' AND length(CAST(profile_id AS BLOB)) BETWEEN 1 AND 128),
  profile_sha256 BLOB NOT NULL
    CHECK(typeof(profile_sha256) = 'blob' AND length(profile_sha256) = 32),
  prepared_at_ms INTEGER NOT NULL
    CHECK(typeof(prepared_at_ms) = 'integer' AND prepared_at_ms >= 0),
  FOREIGN KEY(intent_id, issuer, subject, tenant_id)
    REFERENCES pending_run_intents(intent_id, issuer, subject, tenant_id) ON DELETE RESTRICT
) STRICT, WITHOUT ROWID;
PRAGMA user_version = 35;";
