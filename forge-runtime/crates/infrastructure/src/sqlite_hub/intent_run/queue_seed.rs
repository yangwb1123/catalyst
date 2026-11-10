use crate::runtime_domain::{
    MAX_PROMPT_CONTENT_BYTES, MAX_RUN_EVENT_JSON_BYTES, Message, PROTOCOL_VERSION, RunStoreError,
    RuntimeEvent, RuntimeEventKind,
};
use rusqlite::{OptionalExtension, Transaction, params};

use super::{corrupt, source, unavailable};

// Only the fixed two-event seed is read. Its scalar sizes are checked in the
// same snapshot before materializing either JSON document or the source Prompt.
pub(super) fn validate(
    transaction: &Transaction<'_>,
    source: &source::IntentSource,
    run_id: &str,
    prepared_at: u64,
) -> Result<(), RunStoreError> {
    let lengths = bounds(transaction, source, run_id)?;
    let (prompt, first, second) = transaction
        .query_row(
            "SELECT p.content,a.event_json,b.event_json
         FROM prompts p JOIN run_events a ON a.run_id=?1 AND a.seq=1
         JOIN run_events b ON b.run_id=a.run_id AND b.seq=2
         WHERE p.id=?2 AND p.conversation_id=?3 AND p.role='user'",
            params![run_id, source.prompt_id, source.conversation_id],
            |row| {
                Ok((
                    row.get::<_, String>(0)?,
                    row.get::<_, String>(1)?,
                    row.get::<_, String>(2)?,
                ))
            },
        )
        .map_err(|_| corrupt("local intent Run seed cannot be read"))?;
    if [prompt.len(), first.len(), second.len()] != lengths {
        return Err(corrupt("local intent Run seed size is inconsistent"));
    }
    for (encoded, sequence) in [(first, 1), (second, 2)] {
        validate_event(&encoded, source, run_id, prepared_at, sequence, &prompt)?;
    }
    Ok(())
}

fn bounds(
    transaction: &Transaction<'_>,
    source: &source::IntentSource,
    run_id: &str,
) -> Result<[usize; 3], RunStoreError> {
    let lengths = transaction
        .query_row(
            "SELECT length(CAST(p.content AS BLOB)),length(CAST(a.event_json AS BLOB)),
                length(CAST(b.event_json AS BLOB))
         FROM prompts p JOIN run_events a ON a.run_id=?1 AND a.seq=1
         JOIN run_events b ON b.run_id=a.run_id AND b.seq=2 WHERE p.id=?2",
            params![run_id, source.prompt_id],
            |row| {
                Ok([
                    row.get::<_, i64>(0)?,
                    row.get::<_, i64>(1)?,
                    row.get::<_, i64>(2)?,
                ])
            },
        )
        .optional()
        .map_err(unavailable)?
        .ok_or_else(|| corrupt("local intent Run seed is incomplete"))?;
    let mut sizes = [0; 3];
    let limits = [
        MAX_PROMPT_CONTENT_BYTES,
        MAX_RUN_EVENT_JSON_BYTES,
        MAX_RUN_EVENT_JSON_BYTES,
    ];
    for (index, length) in lengths.into_iter().enumerate() {
        let bytes = usize::try_from(length)
            .map_err(|_| corrupt("local intent Run seed size is invalid"))?;
        if bytes == 0 || bytes > limits[index] {
            return Err(corrupt(
                "local intent Run seed exceeds its source byte limit",
            ));
        }
        sizes[index] = bytes;
    }
    Ok(sizes)
}

fn validate_event(
    encoded: &str,
    source: &source::IntentSource,
    run_id: &str,
    prepared_at: u64,
    sequence: u64,
    prompt: &str,
) -> Result<(), RunStoreError> {
    let event: RuntimeEvent = serde_json::from_str(encoded)
        .map_err(|_| corrupt("local intent Run seed envelope is invalid"))?;
    if event.v != PROTOCOL_VERSION
        || event.session_id != source.conversation_id
        || event.run_id != run_id
        || event.seq != sequence
        || event.emitted_at_ms != prepared_at
    {
        return Err(corrupt(
            "local intent Run seed envelope differs from its source",
        ));
    }
    let valid = match (sequence, event.kind) {
        (1, RuntimeEventKind::RunStarted { prompt: text })
        | (
            2,
            RuntimeEventKind::MessageCommitted {
                message: Message::User { text },
            },
        ) => text == prompt,
        _ => false,
    };
    if !valid {
        return Err(corrupt("local intent Run seed differs from its source"));
    }
    Ok(())
}
