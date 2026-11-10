use crate::runtime_domain::{
    LOCAL_INTENT_RUN_PROFILE_VERSION, LocalIntentRunProfile, LocalIntentSelection,
    MAX_RUN_EXECUTION_JSON_BYTES, PROTOCOL_VERSION, RunExecution, RunStoreError,
};
use rusqlite::{OptionalExtension, Transaction};

use super::{corrupt, run_key, source, timestamp, unavailable};

#[path = "queue_seed.rs"]
mod seed;

const MAX_SAFE_INTEGER: u64 = 9_007_199_254_740_991;

pub(super) fn validate(
    transaction: &Transaction<'_>,
    selection: &LocalIntentSelection,
    source: &source::IntentSource,
    run_id: &str,
    prepared_at: u64,
) -> Result<(), RunStoreError> {
    let row = transaction
        .query_row(
            "SELECT conversation_id,prompt_id,project_id,created_at_ms,idempotency_key,
                protocol_version,length(CAST(execution_json AS BLOB))
         FROM runs WHERE id=?1",
            [run_id],
            |row| {
                Ok((
                    row.get::<_, String>(0)?,
                    row.get::<_, String>(1)?,
                    row.get::<_, String>(2)?,
                    timestamp(row, 3)?,
                    row.get::<_, String>(4)?,
                    row.get::<_, u16>(5)?,
                    row.get::<_, i64>(6)?,
                ))
            },
        )
        .optional()
        .map_err(unavailable)?
        .ok_or_else(|| corrupt("local intent binding references a missing Run"))?;
    let (conversation, prompt, project, created_at, key, version, execution_bytes) = row;
    let bytes = usize::try_from(execution_bytes)
        .map_err(|_| corrupt("local intent Run execution size is invalid"))?;
    if conversation != source.conversation_id
        || prompt != source.prompt_id
        || project != source.project_id
        || created_at != prepared_at
        || prepared_at < source.submitted_at
        || prepared_at > MAX_SAFE_INTEGER
        || key != run_key(&selection.intent_id)
        || version != PROTOCOL_VERSION
        || bytes == 0
        || bytes > MAX_RUN_EXECUTION_JSON_BYTES
    {
        return Err(corrupt("local intent binding differs from its Run"));
    }
    validate_execution(transaction, source, run_id, bytes)?;
    seed::validate(transaction, source, run_id, prepared_at)
}

fn validate_execution(
    transaction: &Transaction<'_>,
    source: &source::IntentSource,
    run_id: &str,
    expected_bytes: usize,
) -> Result<(), RunStoreError> {
    let encoded: String = transaction
        .query_row(
            "SELECT execution_json FROM runs WHERE id=?1",
            [run_id],
            |row| row.get(0),
        )
        .map_err(unavailable)?;
    if encoded.len() != expected_bytes {
        return Err(corrupt("local intent Run execution size is inconsistent"));
    }
    let execution: RunExecution = serde_json::from_str(&encoded)
        .map_err(|_| corrupt("local intent Run execution is invalid"))?;
    if serde_json::to_string(&execution)
        .map_err(|_| corrupt("local intent Run execution cannot be encoded"))?
        != encoded
    {
        return Err(corrupt("local intent Run execution is not canonical"));
    }
    let profile = LocalIntentRunProfile {
        v: LOCAL_INTENT_RUN_PROFILE_VERSION,
        profile_id: source.profile_id.clone(),
        execution,
    };
    let digest = profile
        .digest()
        .map_err(|_| corrupt("local intent Run execution profile is invalid"))?;
    if source.profile_sha256.as_slice() != digest {
        return Err(corrupt(
            "local intent Run differs from its execution profile pin",
        ));
    }
    Ok(())
}
