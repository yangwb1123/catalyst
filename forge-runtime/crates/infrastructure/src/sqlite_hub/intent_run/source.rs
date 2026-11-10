use crate::runtime_domain::{LocalIntentSelection, PrepareIntentRun, RunEntity, RunStoreError};
use rusqlite::{OptionalExtension, Transaction, params};

use super::{conflict, corrupt, unavailable};

pub(super) struct IntentSource {
    pub conversation_id: String,
    pub prompt_id: String,
    pub grant_id: String,
    pub submitted_at: u64,
    pub project_id: String,
    pub profile_id: String,
    pub profile_sha256: Vec<u8>,
}

pub(super) fn load(
    transaction: &Transaction<'_>,
    request: &PrepareIntentRun,
    digest: &[u8; 32],
) -> Result<IntentSource, RunStoreError> {
    let source = load_selection(transaction, &super::selection(request), true)?;
    if source.profile_id != request.profile.profile_id || source.profile_sha256.as_slice() != digest
    {
        return Err(conflict(
            "pending intent Project or execution profile differs",
        ));
    }
    Ok(source)
}

pub(super) fn load_selected(
    transaction: &Transaction<'_>,
    request: &LocalIntentSelection,
) -> Result<IntentSource, RunStoreError> {
    load_selection(transaction, request, false)
}

fn load_selection(
    transaction: &Transaction<'_>,
    request: &LocalIntentSelection,
    preparing: bool,
) -> Result<IntentSource, RunStoreError> {
    let source = transaction.query_row(
        "SELECT i.conversation_id, i.prompt_id, i.consent_grant_id, i.submitted_at_ms,
                i.project_id, i.profile_id, i.profile_sha256
         FROM pending_run_intents i JOIN conversation_owners o ON o.conversation_id=i.conversation_id
         WHERE i.intent_id=?1 AND i.issuer=?2 AND i.subject=?3 AND i.tenant_id=?4
           AND o.issuer=i.issuer AND o.subject=i.subject AND o.tenant_id=i.tenant_id",
        params![request.intent_id, request.owner.issuer, request.owner.subject, request.owner.tenant_id],
        |row| Ok(IntentSource { conversation_id: row.get(0)?, prompt_id: row.get(1)?,
            grant_id: row.get(2)?, submitted_at: super::timestamp(row, 3)?,
            project_id: row.get(4)?, profile_id: row.get(5)?, profile_sha256: row.get(6)? }),
    ).optional().map_err(unavailable)?;
    let Some(source) = source else {
        return Err(RunStoreError::NotFound {
            entity: RunEntity::Run,
            id: request.intent_id.clone(),
        });
    };
    if source.project_id != request.project_id {
        return Err(if preparing {
            conflict("pending intent Project or execution profile differs")
        } else {
            RunStoreError::NotFound {
                entity: RunEntity::Run,
                id: request.intent_id.clone(),
            }
        });
    }
    if source.profile_sha256.len() != 32 {
        return Err(corrupt(
            "pending intent execution profile digest is invalid",
        ));
    }
    validate_source(transaction, request, &source)?;
    validate_binding(transaction, request, &source)?;
    Ok(source)
}

fn validate_source(
    transaction: &Transaction<'_>,
    request: &LocalIntentSelection,
    source: &IntentSource,
) -> Result<(), RunStoreError> {
    let valid: bool = transaction
        .query_row(
            "SELECT EXISTS(SELECT 1 FROM conversations c JOIN prompts p ON p.conversation_id=c.id
          JOIN pending_run_intent_events e ON e.intent_id=?1
          JOIN project_execution_consent_grants g ON g.grant_id=?9
          JOIN project_execution_consent_events ge ON ge.grant_id=g.grant_id
          WHERE c.id=?2 AND c.scope_kind='project' AND c.scope_id=?3
            AND p.id=?4 AND p.role='user' AND e.event_sequence=1 AND e.event_kind='submitted'
            AND e.occurred_at_ms=?5 AND e.issuer=?6 AND e.subject=?7 AND e.tenant_id=?8
            AND g.issuer=?6 AND g.subject=?7 AND g.tenant_id=?8 AND g.project_id=?3
            AND g.profile_id=?10 AND g.profile_sha256=?11 AND g.granted_at_ms<=?5
            AND ge.event_sequence=1 AND ge.event_kind='granted'
            AND ge.occurred_at_ms=g.granted_at_ms AND ge.issuer=g.issuer
            AND ge.subject=g.subject AND ge.tenant_id=g.tenant_id)",
            params![
                request.intent_id,
                source.conversation_id,
                request.project_id,
                source.prompt_id,
                i64::try_from(source.submitted_at).map_err(unavailable)?,
                request.owner.issuer,
                request.owner.subject,
                request.owner.tenant_id,
                source.grant_id,
                source.profile_id,
                source.profile_sha256
            ],
            |row| row.get(0),
        )
        .map_err(unavailable)?;
    if !valid {
        return Err(corrupt("pending intent source references are inconsistent"));
    }
    Ok(())
}

fn validate_binding(
    transaction: &Transaction<'_>,
    request: &LocalIntentSelection,
    source: &IntentSource,
) -> Result<(), RunStoreError> {
    let diverged: bool = transaction.query_row(
        "SELECT EXISTS(SELECT 1 FROM intent_run_bindings WHERE intent_id=?1 AND
          (issuer<>?2 OR subject<>?3 OR tenant_id<>?4 OR project_id<>?5 OR profile_id<>?6 OR profile_sha256<>?7))",
        params![request.intent_id, request.owner.issuer, request.owner.subject, request.owner.tenant_id,
            request.project_id, source.profile_id, source.profile_sha256], |row| row.get(0),
    ).map_err(unavailable)?;
    if diverged {
        return Err(corrupt(
            "intent Run binding differs from its immutable source",
        ));
    }
    Ok(())
}

pub(super) fn validate_consent(
    transaction: &Transaction<'_>,
    request: &PrepareIntentRun,
    source: &IntentSource,
    now: u64,
) -> Result<(), RunStoreError> {
    if now < source.submitted_at {
        return Err(conflict("clock precedes pending intent submission"));
    }
    let valid: bool = transaction
        .query_row(
            "SELECT EXISTS(SELECT 1 FROM project_execution_consent_grants g
          WHERE g.grant_id=?1 AND g.issuer=?2 AND g.subject=?3 AND g.tenant_id=?4
            AND g.project_id=?5 AND g.profile_id=?6 AND g.profile_sha256=?7
            AND g.granted_at_ms<=?8 AND g.expires_at_ms>?9
            AND EXISTS(SELECT 1 FROM project_execution_consent_events e WHERE e.grant_id=g.grant_id
              AND e.event_sequence=1 AND e.event_kind='granted' AND e.occurred_at_ms=g.granted_at_ms
              AND e.issuer=g.issuer AND e.subject=g.subject AND e.tenant_id=g.tenant_id)
            AND NOT EXISTS(SELECT 1 FROM project_execution_consent_events e
              WHERE e.grant_id=g.grant_id AND e.event_sequence=2))",
            params![
                source.grant_id,
                request.owner.issuer,
                request.owner.subject,
                request.owner.tenant_id,
                request.project_id,
                request.profile.profile_id,
                request.profile.digest()?.as_slice(),
                i64::try_from(source.submitted_at).map_err(unavailable)?,
                i64::try_from(now).map_err(unavailable)?
            ],
            |row| row.get(0),
        )
        .map_err(unavailable)?;
    if !valid {
        return Err(conflict(
            "source execution consent is expired, revoked, or inconsistent",
        ));
    }
    Ok(())
}
