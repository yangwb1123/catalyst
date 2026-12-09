use crate::runtime_domain::{
    LocalIntentPage, LocalIntentPageRequest, LocalIntentSelection, LocalIntentSummary,
    MAX_LOCAL_INTENT_PAGE_LIMIT, PendingRunIntent, PendingRunIntentCursor, PendingRunIntentStatus,
    RunEntity, RunStoreError,
};
use rusqlite::{Connection, OptionalExtension, Transaction, TransactionBehavior, params};

use super::{conflict, corrupt, source, timestamp, unavailable, validate_selection};

#[path = "queue_projection.rs"]
mod projection;

const MAX_SAFE_INTEGER: u64 = 9_007_199_254_740_991;
const MAX_SOURCE_EVENT_BYTES: usize = 1024 * 1024;

pub(super) fn validate_page(request: &LocalIntentPageRequest) -> Result<(), RunStoreError> {
    let selection = LocalIntentSelection {
        owner: request.owner.clone(),
        project_id: request.project_id.clone(),
        intent_id: request
            .before
            .as_ref()
            .map_or_else(|| "page".into(), |cursor| cursor.intent_id.clone()),
    };
    validate_selection(&selection)?;
    if !(1..=MAX_LOCAL_INTENT_PAGE_LIMIT).contains(&request.limit)
        || request
            .before
            .as_ref()
            .is_some_and(|cursor| cursor.submitted_at_ms > MAX_SAFE_INTEGER)
    {
        return Err(conflict("invalid local intent page bounds"));
    }
    Ok(())
}

pub(super) fn page(
    connection: &mut Connection,
    request: &LocalIntentPageRequest,
) -> Result<LocalIntentPage, RunStoreError> {
    validate_page(request)?;
    let transaction = connection
        .transaction_with_behavior(TransactionBehavior::Deferred)
        .map_err(unavailable)?;
    ensure_project(&transaction, &request.project_id)?;
    let candidates = candidates(&transaction, request)?;
    let mut has_more = candidates.len() > request.limit;
    let mut source_bytes = 0;
    let mut intents = Vec::with_capacity(request.limit.min(candidates.len()));
    for admission in candidates.into_iter().take(request.limit) {
        let selection = LocalIntentSelection {
            owner: request.owner.clone(),
            project_id: request.project_id.clone(),
            intent_id: admission.intent_id.clone(),
        };
        match project(&transaction, &selection, admission, &mut source_bytes)? {
            Some(intent) => intents.push(intent),
            None if intents.is_empty() => return Err(budget_error()),
            None => {
                has_more = true;
                break;
            }
        }
    }
    let next_cursor = has_more
        .then(|| {
            intents.last().map(|intent| PendingRunIntentCursor {
                submitted_at_ms: intent.admission.submitted_at_ms,
                intent_id: intent.admission.intent_id.clone(),
            })
        })
        .flatten();
    transaction.commit().map_err(unavailable)?;
    Ok(LocalIntentPage {
        project_id: request.project_id.clone(),
        intents,
        next_cursor,
        has_more,
    })
}

pub(super) fn observe(
    connection: &mut Connection,
    selection: &LocalIntentSelection,
) -> Result<LocalIntentSummary, RunStoreError> {
    validate_selection(selection)?;
    let transaction = connection
        .transaction_with_behavior(TransactionBehavior::Deferred)
        .map_err(unavailable)?;
    let observation = observe_snapshot(&transaction, selection)?;
    transaction.commit().map_err(unavailable)?;
    Ok(observation)
}

pub(super) fn observe_snapshot(
    transaction: &Transaction<'_>,
    selection: &LocalIntentSelection,
) -> Result<LocalIntentSummary, RunStoreError> {
    let admission = transaction
        .query_row(
            &format!("{SCOPED_INTENTS} AND i.intent_id = ?5"),
            params![
                selection.owner.issuer,
                selection.owner.subject,
                selection.owner.tenant_id,
                selection.project_id,
                selection.intent_id
            ],
            decode_admission,
        )
        .optional()
        .map_err(unavailable)?
        .ok_or_else(|| RunStoreError::NotFound {
            entity: RunEntity::Run,
            id: selection.intent_id.clone(),
        })?;
    project(transaction, selection, admission, &mut 0)?.ok_or_else(budget_error)
}

fn project(
    transaction: &Transaction<'_>,
    selection: &LocalIntentSelection,
    admission: PendingRunIntent,
    source_bytes: &mut usize,
) -> Result<Option<LocalIntentSummary>, RunStoreError> {
    validate_admission(&admission)?;
    let source = source::load_selected(transaction, selection)?;
    projection::project(transaction, selection, admission, &source, source_bytes)
}

const SCOPED_INTENTS: &str =
    "SELECT i.intent_id, i.conversation_id, i.prompt_id, i.project_id, i.profile_id,
            i.submitted_at_ms, i.aggregate_version, i.status
     FROM pending_run_intents i
     JOIN projects p ON p.id=i.project_id
     JOIN conversations c ON c.id=i.conversation_id
     JOIN conversation_owners o ON o.conversation_id=i.conversation_id
     WHERE i.issuer=?1 AND i.subject=?2 AND i.tenant_id=?3 AND i.project_id=?4
       AND o.issuer=i.issuer AND o.subject=i.subject AND o.tenant_id=i.tenant_id
       AND c.scope_kind='project' AND c.scope_id=i.project_id";

fn candidates(
    transaction: &Transaction<'_>,
    request: &LocalIntentPageRequest,
) -> Result<Vec<PendingRunIntent>, RunStoreError> {
    candidates_with_observer(transaction, request, |_| {})
}

fn candidates_with_observer(
    transaction: &Transaction<'_>,
    request: &LocalIntentPageRequest,
    after_query: impl FnOnce(&rusqlite::Statement<'_>),
) -> Result<Vec<PendingRunIntent>, RunStoreError> {
    // These columns and the pagination index use the schema's default BINARY
    // collation. Keep the tuple bare so SQLite can seek on both key columns.
    let cursor_predicate = if request.before.is_some() {
        "AND (i.submitted_at_ms, i.intent_id) < (?5, ?6)"
    } else {
        ""
    };
    let mut statement = transaction
        .prepare(&format!(
            "{SCOPED_INTENTS} {cursor_predicate}
             ORDER BY i.submitted_at_ms DESC, i.intent_id COLLATE BINARY DESC LIMIT ?7"
        ))
        .map_err(unavailable)?;
    let cursor_time = request
        .before
        .as_ref()
        .map(|cursor| i64::try_from(cursor.submitted_at_ms))
        .transpose()
        .map_err(unavailable)?;
    let cursor_id = request
        .before
        .as_ref()
        .map(|cursor| cursor.intent_id.as_str());
    let limit = i64::try_from(request.limit + 1).map_err(unavailable)?;
    let result = statement
        .query_map(
            params![
                request.owner.issuer,
                request.owner.subject,
                request.owner.tenant_id,
                request.project_id,
                cursor_time,
                cursor_id,
                limit
            ],
            decode_admission,
        )
        .map_err(unavailable)?
        .collect::<Result<Vec<_>, _>>()
        .map_err(unavailable);
    after_query(&statement);
    result
}

fn decode_admission(row: &rusqlite::Row<'_>) -> rusqlite::Result<PendingRunIntent> {
    if row.get::<_, String>(7)? != "pending" {
        return Err(rusqlite::Error::InvalidQuery);
    }
    Ok(PendingRunIntent {
        intent_id: row.get(0)?,
        conversation_id: row.get(1)?,
        prompt_id: row.get(2)?,
        project_id: row.get(3)?,
        profile_id: row.get(4)?,
        submitted_at_ms: timestamp(row, 5)?,
        aggregate_version: timestamp(row, 6)?,
        latest_sequence: 1,
        status: PendingRunIntentStatus::Pending,
    })
}

fn validate_admission(intent: &PendingRunIntent) -> Result<(), RunStoreError> {
    for id in [
        &intent.intent_id,
        &intent.conversation_id,
        &intent.prompt_id,
        &intent.project_id,
        &intent.profile_id,
    ] {
        if id.trim().is_empty()
            || id.trim() != id
            || id.len() > 128
            || id.chars().any(char::is_control)
        {
            return Err(corrupt("stored local intent identity is invalid"));
        }
    }
    if intent.submitted_at_ms > MAX_SAFE_INTEGER
        || intent.aggregate_version == 0
        || intent.aggregate_version > MAX_SAFE_INTEGER
    {
        return Err(corrupt("stored local intent metadata is invalid"));
    }
    Ok(())
}

fn ensure_project(transaction: &Transaction<'_>, project_id: &str) -> Result<(), RunStoreError> {
    let exists: bool = transaction
        .query_row(
            "SELECT EXISTS(SELECT 1 FROM projects WHERE id=?1)",
            [project_id],
            |row| row.get(0),
        )
        .map_err(unavailable)?;
    if exists {
        Ok(())
    } else {
        Err(RunStoreError::NotFound {
            entity: RunEntity::Project,
            id: project_id.into(),
        })
    }
}

fn budget_error() -> RunStoreError {
    conflict("local intent Run observation exceeds its source byte budget")
}

#[cfg(test)]
#[path = "../tests/intent_queue.rs"]
mod tests;
