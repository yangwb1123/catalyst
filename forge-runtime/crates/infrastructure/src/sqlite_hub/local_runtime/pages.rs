use rusqlite::{Row, Transaction, params};

use super::{
    Conversation, HubStoreError, MAX_HUB_ENTITY_ID_BYTES, OwnedRunCursor, OwnedRunPage, corrupt,
    local_run_summary, read_error, rows,
};

// Matches the Hub application input bound. Borrow SQLite TEXT before allocating.
pub(super) const MAX_TITLE_BYTES: usize = 256;

pub(super) fn sessions(
    tx: &Transaction<'_>,
    project_id: &str,
    before: Option<(i64, &str)>,
    size: u16,
) -> Result<(Vec<Conversation>, bool), HubStoreError> {
    // v36 indexes scope by update time. Sort only keys from the selected
    // Project by creation time, then fetch titles for the bounded page.
    let mut statement = tx
        .prepare(
            "WITH page AS MATERIALIZED (
             SELECT c.id FROM conversations AS c
             WHERE c.scope_kind = 'project' AND c.scope_id = ?1
               AND NOT EXISTS (SELECT 1 FROM conversation_owners WHERE conversation_id = c.id)
               AND (?2 IS NULL OR (c.created_at_ms, c.id) < (?2, ?3))
             ORDER BY c.created_at_ms DESC, c.id DESC LIMIT ?4
         )
         SELECT c.id, c.scope_kind, c.scope_id, c.title, c.created_at_ms, c.updated_at_ms
         FROM page JOIN conversations c ON c.id = page.id
         ORDER BY c.created_at_ms DESC, c.id DESC",
        )
        .map_err(read_error)?;
    let (time, id) = before.unzip();
    let mut selected = statement
        .query(params![project_id, time, id, size + 1])
        .map_err(read_error)?;
    let mut sessions = Vec::new();
    while let Some(row) = selected.next().map_err(read_error)? {
        if sessions.len() == usize::from(size) {
            return Ok((sessions, true));
        }
        checked_id(row)?;
        checked_text(row, 3, MAX_TITLE_BYTES)?;
        sessions.push(rows::conversation(row).map_err(read_error)?);
    }
    Ok((sessions, false))
}

pub(super) fn runs(
    tx: &Transaction<'_>,
    project_id: &str,
    conversation_id: &str,
    before: Option<(i64, &str)>,
    size: u16,
) -> Result<OwnedRunPage, HubStoreError> {
    // Keep the tuple bare so the runs_conversation index can seek directly.
    let predicate = if before.is_some() {
        "AND (created_at_ms, id) < (?3, ?4)"
    } else {
        ""
    };
    let mut statement = tx
        .prepare(&format!(
            "SELECT id FROM runs WHERE conversation_id = ?1 AND project_id = ?2
         {predicate} ORDER BY created_at_ms DESC, id DESC LIMIT ?5"
        ))
        .map_err(read_error)?;
    let (time, id) = before.unzip();
    let mut selected = statement
        .query(params![conversation_id, project_id, time, id, size + 1])
        .map_err(read_error)?;
    let mut runs = Vec::new();
    let mut source_bytes = 0;
    let mut has_more = false;
    while let Some(row) = selected.next().map_err(read_error)? {
        if runs.len() == usize::from(size) {
            has_more = true;
            break;
        }
        let id = checked_id(row)?;
        let Some(summary) = local_run_summary(tx, conversation_id, id, &mut source_bytes)? else {
            has_more = true;
            break;
        };
        runs.push(summary);
    }
    let next_cursor = runs.last().filter(|_| has_more).map(|last| OwnedRunCursor {
        created_at_ms: last.created_at_ms,
        run_id: last.run_id.clone(),
    });
    Ok(OwnedRunPage {
        conversation_id: conversation_id.to_owned(),
        runs,
        next_cursor,
        has_more,
    })
}

pub(super) fn checked_id<'a>(row: &'a Row<'_>) -> Result<&'a str, HubStoreError> {
    let id = checked_text(row, 0, MAX_HUB_ENTITY_ID_BYTES)?;
    if id.trim() != id {
        return Err(corrupt("invalid local history identifier"));
    }
    Ok(id)
}

pub(super) fn checked_text<'a>(
    row: &'a Row<'_>,
    index: usize,
    limit: usize,
) -> Result<&'a str, HubStoreError> {
    let rusqlite::types::ValueRef::Text(bytes) = row.get_ref(index).map_err(read_error)? else {
        return Err(corrupt("invalid local history text"));
    };
    if bytes.len() > limit {
        return Err(corrupt("local history text exceeds its byte limit"));
    }
    let text = std::str::from_utf8(bytes).map_err(|_| corrupt("invalid local history text"))?;
    if text.trim().is_empty() {
        return Err(corrupt("invalid local history text size"));
    }
    Ok(text)
}
