use rusqlite::{Transaction, params};

use super::{
    HubStoreError, MAX_HUB_ENTITY_ID_BYTES, OwnedRunStatus, OwnedRunSummary, RuntimeEvent,
    decode_event_bytes, decode_event_envelope, decode_run_summary, decode_sequence,
    decode_timestamp, event_json_at, query, validate_identifier,
};

/// A local `begin_run` may commit before its first event. Keep that exception
/// out of the owner and intent projections, which require an initial event.
pub(in crate::sqlite_hub) fn local_run_summary(
    transaction: &Transaction<'_>,
    conversation_id: &str,
    run_id: &str,
    source_event_bytes: &mut usize,
) -> Result<Option<OwnedRunSummary>, HubStoreError> {
    check_local_prompt(transaction, conversation_id, run_id)?;
    let (run_id, prompt_id, created_at, sequence, event_bytes) =
        query::run_summary(transaction, conversation_id, run_id)?;
    if sequence == 0 && event_bytes == 0 {
        validate_identifier(&run_id, "Run")?;
        validate_identifier(&prompt_id, "Prompt")?;
        return Ok(Some(OwnedRunSummary {
            run_id,
            prompt_id,
            created_at_ms: decode_timestamp(created_at, "Run creation timestamp")?,
            latest_sequence: 0,
            status: OwnedRunStatus::Nonterminal,
        }));
    }
    decode_run_summary(
        transaction,
        conversation_id,
        run_id,
        prompt_id,
        created_at,
        sequence,
        event_bytes,
        source_event_bytes,
    )
}

// The foreign keys on runs enforce existence separately. Check the joint
// binding before loading an ID, including for a Run without a journal yet.
fn check_local_prompt(
    transaction: &Transaction<'_>,
    conversation_id: &str,
    run_id: &str,
) -> Result<(), HubStoreError> {
    let bound: bool = transaction
        .query_row(
            "SELECT EXISTS(
            SELECT 1 FROM runs r JOIN prompts p ON p.id = r.prompt_id
            WHERE r.id = ?1 AND r.conversation_id = ?2
              AND p.conversation_id = r.conversation_id AND p.role = 'user'
              AND length(CAST(r.prompt_id AS BLOB)) BETWEEN 1 AND ?3
        )",
            params![
                run_id,
                conversation_id,
                i64::try_from(MAX_HUB_ENTITY_ID_BYTES)
                    .map_err(|_| query::corrupt("invalid identifier limit"))?
            ],
            |row| row.get(0),
        )
        .map_err(super::read_error)?;
    if !bound {
        return Err(query::corrupt("invalid local Run Prompt binding"));
    }
    Ok(())
}

/// Reads one bounded, typed latest event in the caller's already scoped snapshot.
/// This does not replay or validate the complete journal prefix.
pub(in crate::sqlite_hub) fn bounded_latest_run_event(
    transaction: &Transaction<'_>,
    conversation_id: &str,
    run_id: &str,
) -> Result<RuntimeEvent, HubStoreError> {
    let (_, _, _, sequence, event_bytes) =
        query::run_summary(transaction, conversation_id, run_id)?;
    let sequence = decode_sequence(sequence)?;
    let bytes = decode_event_bytes(event_bytes)?;
    let encoded = event_json_at(transaction, run_id, sequence, bytes)?;
    let (_, event) = decode_event_envelope(&encoded, run_id, conversation_id, sequence)?;
    Ok(event)
}

/// Projects one already scoped Run in the caller's read snapshot. The caller
/// supplies a shared source-byte budget so a local Project queue cannot load
/// an unbounded collection of otherwise individually valid event payloads.
pub(in crate::sqlite_hub) fn bounded_run_summary(
    transaction: &Transaction<'_>,
    conversation_id: &str,
    run_id: &str,
    source_event_bytes: &mut usize,
    maximum_source_bytes: usize,
) -> Result<Option<OwnedRunSummary>, HubStoreError> {
    let (run_id, prompt_id, created_at, sequence, event_bytes) =
        query::run_summary(transaction, conversation_id, run_id)?;
    let bytes = decode_event_bytes(event_bytes)?;
    if source_event_bytes.saturating_add(bytes) > maximum_source_bytes {
        return Ok(None);
    }
    decode_run_summary(
        transaction,
        conversation_id,
        run_id,
        prompt_id,
        created_at,
        sequence,
        event_bytes,
        source_event_bytes,
    )
}
