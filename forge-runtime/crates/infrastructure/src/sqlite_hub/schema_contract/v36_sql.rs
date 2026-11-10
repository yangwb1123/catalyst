// SQLite v36 records local cancellation separately from frozen admission/binding rows.
pub(super) const MIGRATE_V35_TO_V36_SQL: &str = r"CREATE TABLE local_intent_cancellations (
  intent_id TEXT NOT NULL PRIMARY KEY
    CHECK(typeof(intent_id) = 'text' AND length(CAST(intent_id AS BLOB)) BETWEEN 1 AND 128),
  issuer TEXT NOT NULL
    CHECK(typeof(issuer) = 'text' AND length(CAST(issuer AS BLOB)) BETWEEN 1 AND 2048),
  subject TEXT NOT NULL
    CHECK(typeof(subject) = 'text' AND length(CAST(subject AS BLOB)) BETWEEN 1 AND 255),
  tenant_id TEXT NOT NULL
    CHECK(typeof(tenant_id) = 'text' AND length(CAST(tenant_id AS BLOB)) BETWEEN 1 AND 256),
  project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE RESTRICT
    CHECK(typeof(project_id) = 'text' AND length(CAST(project_id AS BLOB)) BETWEEN 1 AND 128),
  run_id TEXT UNIQUE REFERENCES runs(id) ON DELETE RESTRICT
    CHECK(run_id IS NULL OR
      (typeof(run_id) = 'text' AND length(CAST(run_id AS BLOB)) BETWEEN 1 AND 128)),
  cancelled_at_ms INTEGER NOT NULL
    CHECK(typeof(cancelled_at_ms) = 'integer' AND cancelled_at_ms >= 0),
  FOREIGN KEY(intent_id, issuer, subject, tenant_id)
    REFERENCES pending_run_intents(intent_id, issuer, subject, tenant_id) ON DELETE RESTRICT
) STRICT, WITHOUT ROWID;
CREATE INDEX pending_run_intents_owner_project_page
  ON pending_run_intents(
    issuer, subject, tenant_id, project_id, submitted_at_ms DESC, intent_id DESC
  );
PRAGMA user_version = 36;";
