//! One project-wide creation order across local sessions. Session ownership
//! and task positions are checked in the same snapshot as every returned row.
use rusqlite::{Transaction, params};

use super::{
    HubStoreError, LocalRuntimeReader, LocalTask, MAX_HUB_ENTITY_ID_BYTES, OwnedRunCursor,
    control::matches_control_keys, invalid_page, local_run_summary, page_limit, pages, read_error,
    validate_identifier,
};

#[cfg(test)]
mod tests;

// Reuse the exact visibility predicate for the cursor anchor and the page.
const LOCAL_RUNS: &str = "FROM conversations c JOIN runs r ON r.conversation_id = c.id
    WHERE c.scope_kind = 'project' AND c.scope_id = ?1 AND r.project_id = ?1
      AND NOT EXISTS (SELECT 1 FROM conversation_owners o WHERE o.conversation_id = c.id)";

impl LocalRuntimeReader {
    /// Read local project tasks newest first, before an exclusive Run creation
    /// key. The boolean indicates more rows, including a page cut short by the
    /// aggregate latest-event byte budget. Continue from the last returned Run.
    ///
    /// # Errors
    /// Rejects invalid limits, invisible cursor anchors and corrupt bindings.
    pub fn tasks(
        &self,
        before: Option<&OwnedRunCursor>,
        limit: usize,
    ) -> Result<(Vec<LocalTask>, bool), HubStoreError> {
        let size = page_limit(limit)?;
        self.snapshot(|tx| {
            let key = before
                .map(|cursor| anchor(tx, self.project_id(), cursor))
                .transpose()?;
            page(tx, self.project_id(), key, size)
        })
    }
}

fn anchor<'a>(
    tx: &Transaction<'_>,
    project: &str,
    cursor: &'a OwnedRunCursor,
) -> Result<(i64, &'a str), HubStoreError> {
    let id = cursor.run_id.as_str();
    validate_identifier(id, "Run cursor")?;
    let time = i64::try_from(cursor.created_at_ms)
        .map_err(|_| invalid_page("task cursor timestamp out of range"))?;
    let visible: bool = tx
        .query_row(
            &format!(
                "SELECT EXISTS(SELECT 1 {LOCAL_RUNS}
                AND r.created_at_ms = ?2 AND r.id = ?3
                AND EXISTS(SELECT 1 FROM prompts p WHERE p.id = r.prompt_id
                           AND p.conversation_id = c.id AND p.role = 'user'))"
            ),
            params![project, time, id],
            |row| row.get(0),
        )
        .map_err(read_error)?;
    if !visible {
        return Err(invalid_page("invalid local task cursor"));
    }
    Ok((time, id))
}

fn page(
    tx: &Transaction<'_>,
    project: &str,
    before: Option<(i64, &str)>,
    size: u16,
) -> Result<(Vec<LocalTask>, bool), HubStoreError> {
    // v36 has a per-session Run index. Keep the tuple bare for the seek
    // and sort only keys before fetching titles for the bounded page.
    let predicate = if before.is_some() {
        "AND (r.created_at_ms, r.id) < (?2, ?3)"
    } else {
        ""
    };
    let mut statement = tx
        .prepare(&format!(
            "WITH page AS MATERIALIZED (
             SELECT r.id, c.id AS session, r.created_at_ms {LOCAL_RUNS} {predicate}
             ORDER BY r.created_at_ms DESC, r.id DESC LIMIT ?4
         )
         SELECT page.id, page.session, c.title FROM page
         JOIN conversations c ON c.id = page.session
         ORDER BY page.created_at_ms DESC, page.id DESC"
        ))
        .map_err(read_error)?;
    let (time, id) = before.unzip();
    let mut rows = statement
        .query(params![project, time, id, size + 1])
        .map_err(read_error)?;
    let mut tasks = Vec::with_capacity(usize::from(size));
    let mut source_bytes = 0;
    while let Some(row) = rows.next().map_err(read_error)? {
        if tasks.len() == usize::from(size) {
            return Ok((tasks, true));
        }
        let run = pages::checked_id(row)?;
        let session = pages::checked_text(row, 1, MAX_HUB_ENTITY_ID_BYTES)?;
        validate_identifier(session, "Conversation")?;
        let Some(summary) = local_run_summary(tx, session, run, &mut source_bytes)? else {
            return Ok((tasks, true));
        };
        tasks.push(LocalTask {
            conversation_id: session.to_owned(),
            title: pages::checked_text(row, 2, pages::MAX_TITLE_BYTES)?.to_owned(),
            summary,
            control: matches_control_keys(tx, run)?,
        });
    }
    Ok((tasks, false))
}
