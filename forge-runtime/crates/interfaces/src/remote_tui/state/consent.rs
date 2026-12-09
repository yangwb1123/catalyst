pub(in crate::remote_command::tui) use crate::remote_command::execution_consent_preview::ExecutionConsentPreview;

#[derive(Clone)]
pub(in crate::remote_command::tui) enum PendingExecutionConsent {
    Grant(PendingExecutionConsentGrant),
    Revoke(PendingExecutionConsentRevoke),
}

#[derive(Clone)]
pub(in crate::remote_command::tui) struct PendingExecutionConsentGrant {
    pub(in crate::remote_command::tui) conversation_id: String,
    pub(in crate::remote_command::tui) project_id: String,
    pub(in crate::remote_command::tui) profile_id: String,
    pub(in crate::remote_command::tui) profile_sha256: String,
    pub(in crate::remote_command::tui) expires_at_ms: u64,
    pub(in crate::remote_command::tui) idempotency_key: String,
    pub(in crate::remote_command::tui) client_instance_id: Option<String>,
}

#[derive(Clone)]
pub(in crate::remote_command::tui) struct PendingExecutionConsentRevoke {
    pub(in crate::remote_command::tui) grant_id: String,
    pub(in crate::remote_command::tui) idempotency_key: String,
}
