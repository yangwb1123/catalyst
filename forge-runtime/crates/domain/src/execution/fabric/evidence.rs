use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};

use super::{
    AttemptRef, EXECUTION_ATTEMPT_V2, EXECUTION_EVIDENCE_V1, EXECUTION_EVIDENCE_V2,
    EffectClassification, ExecutionAttemptV2, ExecutionTarget, ExecutionTargetRef, Mobility,
    ToolInvocationRef,
};
use crate::Capability;

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(untagged)]
pub enum ExecutionEvidence {
    LocalProcessV1(LocalProcessEvidenceV1),
    LocalProcessV2(Box<LocalProcessEvidenceV2>),
    LocalWorkspaceReadV2(Box<LocalWorkspaceReadEvidenceV2>),
    LocalWorkspaceEditV2(Box<LocalWorkspaceEditEvidenceV2>),
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct LocalProcessEvidenceV1 {
    pub v: u16,
    pub attempt_ref: AttemptRef,
    pub target_ref: ExecutionTargetRef,
    pub source: LocalProcessEvidenceSource,
    pub observation: LocalProcessObservation,
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct LocalProcessEvidenceV2 {
    pub v: u16,
    pub attempt: ExecutionAttemptV2,
    pub source: LocalProcessEvidenceSource,
    pub observation: LocalProcessObservationV2,
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct LocalWorkspaceReadEvidenceV2 {
    pub v: u16,
    pub attempt: ExecutionAttemptV2,
    pub tool_name: WorkspaceReadToolName,
    pub source: LocalWorkspaceReadEvidenceSource,
    pub observation: LocalWorkspaceReadObservation,
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct LocalWorkspaceEditEvidenceV2 {
    pub v: u16,
    pub attempt: ExecutionAttemptV2,
    pub tool_name: WorkspaceEditToolName,
    pub source: LocalWorkspaceEditEvidenceSource,
    pub observation: LocalWorkspaceEditObservation,
}

#[derive(Clone, Copy, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum LocalProcessEvidenceSource {
    LocalProcessObservation,
}

pub type ExecutionEvidenceSource = LocalProcessEvidenceSource;

#[derive(Clone, Copy, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum LocalWorkspaceReadEvidenceSource {
    LocalWorkspaceReadObservation,
}

#[derive(Clone, Copy, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum LocalWorkspaceEditEvidenceSource {
    LocalWorkspaceEditObservation,
}

#[derive(Clone, Copy, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum WorkspaceReadToolName {
    ListFiles,
    SearchText,
    ReadFile,
}

impl WorkspaceReadToolName {
    #[must_use]
    pub const fn event_name(self) -> &'static str {
        match self {
            Self::ListFiles => "list_files",
            Self::SearchText => "search_text",
            Self::ReadFile => "read_file",
        }
    }
}

#[derive(Clone, Copy, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum WorkspaceEditToolName {
    EditFile,
}

impl WorkspaceEditToolName {
    #[must_use]
    pub const fn event_name(self) -> &'static str {
        match self {
            Self::EditFile => "edit_file",
        }
    }
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct LocalProcessObservation {
    /// `None` means the OS did not report a normal exit code.
    pub exit_code: Option<i32>,
    pub rendered_output_bytes: u64,
    pub output_truncated: bool,
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct RenderedOutputDigest {
    pub algorithm: String,
    pub sha256: String,
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct LocalProcessObservationV2 {
    pub rendered_output_bytes: u64,
    pub rendered_output_digest: RenderedOutputDigest,
    pub output_truncated: bool,
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct LocalWorkspaceReadObservation {
    pub rendered_output_bytes: u64,
    pub rendered_output_digest: RenderedOutputDigest,
    pub output_truncated: bool,
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct LocalWorkspaceEditObservation {
    pub rendered_output_bytes: u64,
    pub rendered_output_digest: RenderedOutputDigest,
    pub output_truncated: bool,
}

pub struct LocalEvidenceValidation<'a> {
    pub session_id: &'a str,
    pub run_id: &'a str,
    pub call_id: &'a str,
    pub tool_name: &'a str,
    pub finished_sequence: u64,
    pub output: &'a str,
    pub is_error: bool,
    pub truncated: bool,
}

impl ExecutionEvidence {
    #[must_use]
    pub fn local_process_v2(attempt: ExecutionAttemptV2, output: &str, truncated: bool) -> Self {
        Self::LocalProcessV2(Box::new(LocalProcessEvidenceV2 {
            v: EXECUTION_EVIDENCE_V2,
            attempt,
            source: LocalProcessEvidenceSource::LocalProcessObservation,
            observation: LocalProcessObservationV2 {
                rendered_output_bytes: output_bytes(output),
                rendered_output_digest: output_digest(output),
                output_truncated: truncated,
            },
        }))
    }

    #[must_use]
    pub fn local_workspace_read_v2(
        invocation: ToolInvocationRef,
        tool_name: WorkspaceReadToolName,
        output: &str,
        truncated: bool,
    ) -> Self {
        Self::LocalWorkspaceReadV2(Box::new(LocalWorkspaceReadEvidenceV2 {
            v: EXECUTION_EVIDENCE_V2,
            attempt: ExecutionAttemptV2::local_workspace_read(invocation),
            tool_name,
            source: LocalWorkspaceReadEvidenceSource::LocalWorkspaceReadObservation,
            observation: LocalWorkspaceReadObservation {
                rendered_output_bytes: output_bytes(output),
                rendered_output_digest: output_digest(output),
                output_truncated: truncated,
            },
        }))
    }

    #[must_use]
    pub fn local_workspace_edit_v2(
        invocation: ToolInvocationRef,
        output: &str,
        truncated: bool,
    ) -> Self {
        Self::LocalWorkspaceEditV2(Box::new(LocalWorkspaceEditEvidenceV2 {
            v: EXECUTION_EVIDENCE_V2,
            attempt: ExecutionAttemptV2::local_workspace_edit(invocation),
            tool_name: WorkspaceEditToolName::EditFile,
            source: LocalWorkspaceEditEvidenceSource::LocalWorkspaceEditObservation,
            observation: LocalWorkspaceEditObservation {
                rendered_output_bytes: output_bytes(output),
                rendered_output_digest: output_digest(output),
                output_truncated: truncated,
            },
        }))
    }

    #[must_use]
    pub fn legacy_local_process_v1(
        attempt_ref: AttemptRef,
        target_ref: ExecutionTargetRef,
        exit_code: Option<i32>,
        rendered_output_bytes: u64,
        output_truncated: bool,
    ) -> Self {
        Self::LocalProcessV1(LocalProcessEvidenceV1 {
            v: EXECUTION_EVIDENCE_V1,
            attempt_ref,
            target_ref,
            source: LocalProcessEvidenceSource::LocalProcessObservation,
            observation: LocalProcessObservation {
                exit_code,
                rendered_output_bytes,
                output_truncated,
            },
        })
    }

    /// Validates one durable observation against its `ToolFinished` envelope.
    ///
    /// # Errors
    /// Returns an error for any unsupported version, source/attempt mismatch,
    /// journal identity drift, or rendered-output mismatch.
    pub fn validate_local(
        &self,
        context: &LocalEvidenceValidation<'_>,
    ) -> Result<(), &'static str> {
        if context.is_error {
            return Err("successful local evidence cannot describe a tool error");
        }
        match self {
            Self::LocalProcessV1(evidence) => validate_process_v1(evidence, context),
            Self::LocalProcessV2(evidence) => validate_process_v2(evidence, context),
            Self::LocalWorkspaceReadV2(evidence) => validate_workspace_read_v2(evidence, context),
            Self::LocalWorkspaceEditV2(evidence) => validate_workspace_edit_v2(evidence, context),
        }
    }
}

fn validate_process_v1(
    evidence: &LocalProcessEvidenceV1,
    context: &LocalEvidenceValidation<'_>,
) -> Result<(), &'static str> {
    if evidence.v != EXECUTION_EVIDENCE_V1 || context.tool_name != "exec_command" {
        return Err("legacy process evidence version or tool is unsupported");
    }
    validate_attempt_ref(&evidence.attempt_ref, context)?;
    if evidence.target_ref != ExecutionTarget::local().target_ref {
        return Err("legacy process evidence target is not local");
    }
    validate_legacy_output(
        evidence.observation.rendered_output_bytes,
        evidence.observation.output_truncated,
        context,
    )
}

fn validate_process_v2(
    evidence: &LocalProcessEvidenceV2,
    context: &LocalEvidenceValidation<'_>,
) -> Result<(), &'static str> {
    if evidence.v != EXECUTION_EVIDENCE_V2 || context.tool_name != "exec_command" {
        return Err("process evidence version or tool is unsupported");
    }
    validate_attempt_envelope(&evidence.attempt, context)?;
    if evidence.attempt.v != EXECUTION_ATTEMPT_V2
        || !evidence
            .attempt
            .environment_digest
            .is_valid_for_local_process()
        || evidence.attempt.effect.capability != Capability::Process
        || evidence.attempt.effect.classification != EffectClassification::PotentiallySideEffecting
    {
        return Err("process evidence attempt is invalid");
    }
    validate_output(
        evidence.observation.rendered_output_bytes,
        &evidence.observation.rendered_output_digest,
        evidence.observation.output_truncated,
        context,
    )
}

fn validate_workspace_read_v2(
    evidence: &LocalWorkspaceReadEvidenceV2,
    context: &LocalEvidenceValidation<'_>,
) -> Result<(), &'static str> {
    if evidence.v != EXECUTION_EVIDENCE_V2 || evidence.tool_name.event_name() != context.tool_name {
        return Err("workspace-read evidence version or tool is unsupported");
    }
    validate_attempt_ref(&evidence.attempt.attempt_ref, context)?;
    let expected = ExecutionAttemptV2::local_workspace_read(invocation_from(context));
    if evidence.attempt != expected {
        return Err("workspace-read evidence attempt is invalid");
    }
    validate_output(
        evidence.observation.rendered_output_bytes,
        &evidence.observation.rendered_output_digest,
        evidence.observation.output_truncated,
        context,
    )
}

fn validate_workspace_edit_v2(
    evidence: &LocalWorkspaceEditEvidenceV2,
    context: &LocalEvidenceValidation<'_>,
) -> Result<(), &'static str> {
    if evidence.v != EXECUTION_EVIDENCE_V2 || evidence.tool_name.event_name() != context.tool_name {
        return Err("workspace-edit evidence version or tool is unsupported");
    }
    validate_attempt_ref(&evidence.attempt.attempt_ref, context)?;
    let expected = ExecutionAttemptV2::local_workspace_edit(invocation_from(context));
    if evidence.attempt != expected {
        return Err("workspace-edit evidence attempt is invalid");
    }
    if evidence.observation.output_truncated || context.truncated {
        return Err("workspace-edit output cannot be truncated");
    }
    validate_output(
        evidence.observation.rendered_output_bytes,
        &evidence.observation.rendered_output_digest,
        evidence.observation.output_truncated,
        context,
    )
}

fn validate_attempt_envelope(
    attempt: &ExecutionAttemptV2,
    context: &LocalEvidenceValidation<'_>,
) -> Result<(), &'static str> {
    validate_attempt_ref(&attempt.attempt_ref, context)?;
    if attempt.tool_invocation != invocation_from(context) {
        return Err("evidence tool invocation does not match ToolFinished");
    }
    let target = ExecutionTarget::local();
    if attempt.target != target || attempt.placement_constraint.target_required != target.target_ref
    {
        return Err("evidence attempt target or placement is not local");
    }
    if !attempt.input_artifacts.is_empty()
        || !attempt.output_artifacts.is_empty()
        || attempt.mobility != Mobility::Pinned
    {
        return Err("evidence attempt artifacts or mobility are invalid");
    }
    Ok(())
}

fn validate_attempt_ref(
    attempt_ref: &AttemptRef,
    context: &LocalEvidenceValidation<'_>,
) -> Result<(), &'static str> {
    if attempt_ref.session_id != context.session_id || attempt_ref.run_id != context.run_id {
        return Err("evidence attempt identity does not match the Run");
    }
    if attempt_ref.tool_started_sequence.checked_add(1) != Some(context.finished_sequence) {
        return Err("evidence does not bind to the adjacent ToolStarted event");
    }
    Ok(())
}

fn validate_output(
    rendered_output_bytes: u64,
    rendered_output_digest: &RenderedOutputDigest,
    output_truncated: bool,
    context: &LocalEvidenceValidation<'_>,
) -> Result<(), &'static str> {
    if output_truncated != context.truncated {
        return Err("evidence truncation does not match ToolFinished");
    }
    if output_bytes(context.output) != rendered_output_bytes {
        return Err("evidence output byte count does not match ToolFinished");
    }
    if output_digest(context.output) != *rendered_output_digest {
        return Err("evidence output digest does not match ToolFinished");
    }
    Ok(())
}

fn validate_legacy_output(
    rendered_output_bytes: u64,
    output_truncated: bool,
    context: &LocalEvidenceValidation<'_>,
) -> Result<(), &'static str> {
    if output_truncated != context.truncated {
        return Err("evidence truncation does not match ToolFinished");
    }
    if output_bytes(context.output) != rendered_output_bytes {
        return Err("evidence output byte count does not match ToolFinished");
    }
    Ok(())
}

fn invocation_from(context: &LocalEvidenceValidation<'_>) -> ToolInvocationRef {
    ToolInvocationRef {
        session_id: context.session_id.into(),
        run_id: context.run_id.into(),
        tool_call_id: context.call_id.into(),
        tool_started_sequence: context.finished_sequence.saturating_sub(1),
    }
}

fn output_bytes(output: &str) -> u64 {
    u64::try_from(output.len()).unwrap_or(u64::MAX)
}

fn output_digest(output: &str) -> RenderedOutputDigest {
    RenderedOutputDigest {
        algorithm: "sha256".into(),
        sha256: hex_sha256(output.as_bytes()),
    }
}

fn hex_sha256(bytes: &[u8]) -> String {
    let mut encoded = String::with_capacity(64);
    for byte in Sha256::digest(bytes) {
        use std::fmt::Write as _;
        write!(&mut encoded, "{byte:02x}").expect("writing to a String cannot fail");
    }
    encoded
}

#[cfg(test)]
mod tests;
