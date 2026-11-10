use rusqlite::Transaction;

use super::{
    HubStoreError, OwnedRunSummary, RuntimeEvent, decode_event_bytes, decode_event_envelope,
    decode_run_summary, decode_sequence, latest_event_json, query,
};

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
    let encoded = latest_event_json(transaction, run_id, sequence, bytes)?;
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
