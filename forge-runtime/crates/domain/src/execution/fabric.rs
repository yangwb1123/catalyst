//! Versioned, local-only execution-fabric ABI values.
//!
//! The current adapters describe only process execution, workspace reads, and
//! workspace edits on the current Runtime host. They carry no remote transport
//! or enrollment data.

use serde::{Deserialize, Serialize};

use crate::Capability;

mod evidence;
pub use evidence::{
    ExecutionEvidence, ExecutionEvidenceSource, LocalEvidenceValidation,
    LocalProcessEvidenceSource, LocalProcessEvidenceV1, LocalProcessEvidenceV2,
    LocalProcessObservation, LocalProcessObservationV2, LocalWorkspaceEditEvidenceSource,
    LocalWorkspaceEditEvidenceV2, LocalWorkspaceEditObservation, LocalWorkspaceReadEvidenceSource,
    LocalWorkspaceReadEvidenceV2, LocalWorkspaceReadObservation, RenderedOutputDigest,
    WorkspaceEditToolName, WorkspaceReadToolName,
};

pub const EXECUTION_FABRIC_ABI_VERSION: u16 = 1;
pub const EXECUTION_ATTEMPT_V1: u16 = 1;
pub const EXECUTION_ATTEMPT_V2: u16 = 2;
pub const EXECUTION_EVIDENCE_V1: u16 = 1;
pub const EXECUTION_EVIDENCE_V2: u16 = 2;
pub const LOCAL_EXECUTION_TARGET_ID: &str = "local";
pub const LOCAL_EXECUTION_ADAPTER_ID: &str = "forge.exec_command.local";
pub const LOCAL_EXECUTION_ADAPTER_VERSION: &str = "1";
pub const LOCAL_WORKSPACE_READ_ADAPTER_ID: &str = "forge.workspace_read.local";
pub const LOCAL_WORKSPACE_READ_ADAPTER_VERSION: &str = "1";
pub const LOCAL_WORKSPACE_EDIT_ADAPTER_ID: &str = "forge.workspace_edit.local";
pub const LOCAL_WORKSPACE_EDIT_ADAPTER_VERSION: &str = "1";
pub const WORKSPACE_READ_ENVIRONMENT_REASON: EnvironmentNotCapturedReason =
    EnvironmentNotCapturedReason::WorkspaceReadHasNoChildProcessEnvironment;
pub const WORKSPACE_EDIT_ENVIRONMENT_REASON: EnvironmentNotCapturedReason =
    EnvironmentNotCapturedReason::WorkspaceEditHasNoChildProcessEnvironment;
pub const ENVIRONMENT_DIGEST_ALGORITHM: &str = "sha256";
pub const MAX_ENVIRONMENT_DIGEST_ENTRIES: u16 = 32;
pub const MAX_ENVIRONMENT_DIGEST_REASON_BYTES: usize = 256;

/// Identifies one call at the existing Runtime `ToolStarted` boundary.
#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct ToolInvocationRef {
    pub session_id: String,
    pub run_id: String,
    pub tool_call_id: String,
    pub tool_started_sequence: u64,
}

/// The only target type constructible while the Fabric remains OFF.
#[derive(Clone, Copy, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum ExecutionTargetKind {
    Local,
}

#[derive(Clone, Copy, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum ExecutionTargetStatus {
    Ready,
}

#[derive(Clone, Copy, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum ExecutionTargetScope {
    CurrentRuntimeOnly,
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct ExecutionTargetRef {
    pub target_id: String,
    pub kind: ExecutionTargetKind,
    /// Implicit in-process namespace, not a globally addressable machine or
    /// Coordinator identity.
    pub scope: ExecutionTargetScope,
}

/// Local adapter declaration. It intentionally has no device identity,
/// capability inventory, or transport fields.
#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct ExecutionTarget {
    pub v: u16,
    pub target_ref: ExecutionTargetRef,
    pub adapter_id: String,
    pub adapter_version: String,
    pub status: ExecutionTargetStatus,
}

impl ExecutionTarget {
    #[must_use]
    pub fn local() -> Self {
        Self::local_adapter(LOCAL_EXECUTION_ADAPTER_ID, LOCAL_EXECUTION_ADAPTER_VERSION)
    }

    #[must_use]
    pub fn local_workspace_read() -> Self {
        Self::local_adapter(
            LOCAL_WORKSPACE_READ_ADAPTER_ID,
            LOCAL_WORKSPACE_READ_ADAPTER_VERSION,
        )
    }

    #[must_use]
    pub fn local_workspace_edit() -> Self {
        Self::local_adapter(
            LOCAL_WORKSPACE_EDIT_ADAPTER_ID,
            LOCAL_WORKSPACE_EDIT_ADAPTER_VERSION,
        )
    }

    fn local_adapter(adapter_id: &str, adapter_version: &str) -> Self {
        Self {
            v: EXECUTION_FABRIC_ABI_VERSION,
            target_ref: ExecutionTargetRef {
                target_id: LOCAL_EXECUTION_TARGET_ID.into(),
                kind: ExecutionTargetKind::Local,
                scope: ExecutionTargetScope::CurrentRuntimeOnly,
            },
            adapter_id: adapter_id.into(),
            adapter_version: adapter_version.into(),
            status: ExecutionTargetStatus::Ready,
        }
    }
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
/// Identifies the one local invocation represented here. It is not a remote
/// retry generation, lease epoch, fencing token, or physical-attempt ID.
pub struct AttemptRef {
    pub session_id: String,
    pub run_id: String,
    /// Sequence of the existing `ToolStarted` event; no second lifecycle is
    /// persisted by this ABI.
    pub tool_started_sequence: u64,
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct PlacementConstraint {
    /// The current ABI can require only the current Runtime's local target.
    pub target_required: ExecutionTargetRef,
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(tag = "status", rename_all = "snake_case")]
pub enum LegacyEnvironmentDigest {
    Captured {
        algorithm: String,
        sha256: String,
        entry_count: u16,
    },
    NotCaptured {
        reason: String,
    },
}

impl LegacyEnvironmentDigest {
    /// Validates the bounded representation, not its host provenance.
    #[must_use]
    pub fn is_valid(&self) -> bool {
        match self {
            Self::Captured {
                algorithm,
                sha256,
                entry_count,
            } => {
                algorithm == ENVIRONMENT_DIGEST_ALGORITHM
                    && (1..=MAX_ENVIRONMENT_DIGEST_ENTRIES).contains(entry_count)
                    && sha256.len() == 64
                    && sha256
                        .bytes()
                        .all(|byte| byte.is_ascii_digit() || matches!(byte, b'a'..=b'f'))
            }
            Self::NotCaptured { reason } => {
                !reason.is_empty()
                    && reason.len() <= MAX_ENVIRONMENT_DIGEST_REASON_BYTES
                    && !reason.contains('\0')
            }
        }
    }
}

#[derive(Clone, Copy, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum EnvironmentNotCapturedReason {
    LocalProcessDigestUnavailable,
    SafeEnvironmentNameInvalidUtf8,
    SafeEnvironmentDuplicateNames,
    SafeEnvironmentNameExceedsCaptureBound,
    SafeEnvironmentValueInvalidUtf8,
    SafeEnvironmentValueExceedsCaptureBound,
    SafeEnvironmentTooManyEntries,
    SafeEnvironmentMissingPath,
    SafeEnvironmentManifestExceedsBound,
    SafeEnvironmentSerializationFailed,
    WorkspaceReadHasNoChildProcessEnvironment,
    WorkspaceEditHasNoChildProcessEnvironment,
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(tag = "status", rename_all = "snake_case", deny_unknown_fields)]
pub enum EnvironmentDigest {
    Captured {
        algorithm: String,
        sha256: String,
        entry_count: u16,
    },
    NotCaptured {
        reason: EnvironmentNotCapturedReason,
    },
}

impl EnvironmentDigest {
    /// Validates the bounded representation, not its host provenance.
    #[must_use]
    pub fn is_valid(&self) -> bool {
        match self {
            Self::Captured {
                algorithm,
                sha256,
                entry_count,
            } => valid_captured_environment(algorithm, sha256, *entry_count),
            Self::NotCaptured { .. } => true,
        }
    }

    #[must_use]
    pub fn is_valid_for_local_process(&self) -> bool {
        self.is_valid()
            && !matches!(
                self,
                Self::NotCaptured {
                    reason: EnvironmentNotCapturedReason::WorkspaceReadHasNoChildProcessEnvironment
                        | EnvironmentNotCapturedReason::WorkspaceEditHasNoChildProcessEnvironment
                }
            )
    }
}

fn valid_captured_environment(algorithm: &str, sha256: &str, entry_count: u16) -> bool {
    algorithm == ENVIRONMENT_DIGEST_ALGORITHM
        && (1..=MAX_ENVIRONMENT_DIGEST_ENTRIES).contains(&entry_count)
        && sha256.len() == 64
        && sha256
            .bytes()
            .all(|byte| byte.is_ascii_digit() || matches!(byte, b'a'..=b'f'))
}

/// Declared content-addressed metadata. This value does not prove that bytes
/// exist in a CAS or that the digest matches them.
#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct ArtifactRef {
    pub artifact_id: String,
    pub sha256: String,
    pub media_type: String,
    pub size_bytes: u64,
}

#[derive(Clone, Copy, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum EffectClassification {
    PotentiallySideEffecting,
    ReadOnly,
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct ExecutionEffect {
    pub capability: Capability,
    pub classification: EffectClassification,
}

#[derive(Clone, Copy, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum Mobility {
    Pinned,
}

/// Immutable declaration routed through one local target adapter.
#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct ExecutionAttempt {
    pub v: u16,
    pub attempt_ref: AttemptRef,
    pub tool_invocation: ToolInvocationRef,
    pub target_ref: ExecutionTargetRef,
    pub placement_constraint: PlacementConstraint,
    pub environment_digest: LegacyEnvironmentDigest,
    pub input_artifacts: Vec<ArtifactRef>,
    pub output_artifacts: Vec<ArtifactRef>,
    pub effect: ExecutionEffect,
    pub mobility: Mobility,
}

impl ExecutionAttempt {
    #[must_use]
    pub fn local_process(tool_invocation: ToolInvocationRef) -> Self {
        let target = ExecutionTarget::local().target_ref;
        Self::new_local(
            EXECUTION_ATTEMPT_V1,
            tool_invocation,
            target,
            LegacyEnvironmentDigest::NotCaptured {
                reason: "the current local process runner does not capture a complete environment digest".into(),
            },
            ExecutionEffect {
                capability: Capability::Process,
                classification: EffectClassification::PotentiallySideEffecting,
            },
        )
    }

    #[must_use]
    pub fn local_process_with_environment(
        tool_invocation: ToolInvocationRef,
        environment_digest: LegacyEnvironmentDigest,
    ) -> Self {
        let mut attempt = Self::local_process(tool_invocation);
        attempt.environment_digest = environment_digest;
        attempt
    }

    fn new_local(
        v: u16,
        tool_invocation: ToolInvocationRef,
        target_ref: ExecutionTargetRef,
        environment_digest: LegacyEnvironmentDigest,
        effect: ExecutionEffect,
    ) -> Self {
        Self {
            v,
            attempt_ref: AttemptRef {
                session_id: tool_invocation.session_id.clone(),
                run_id: tool_invocation.run_id.clone(),
                tool_started_sequence: tool_invocation.tool_started_sequence,
            },
            tool_invocation,
            target_ref: target_ref.clone(),
            placement_constraint: PlacementConstraint {
                target_required: target_ref,
            },
            environment_digest,
            input_artifacts: Vec::new(),
            output_artifacts: Vec::new(),
            effect,
            mobility: Mobility::Pinned,
        }
    }
}

/// Strict durable attempt used only by Evidence v2 branches.
#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct ExecutionAttemptV2 {
    pub v: u16,
    pub attempt_ref: AttemptRef,
    pub tool_invocation: ToolInvocationRef,
    pub target: ExecutionTarget,
    pub placement_constraint: PlacementConstraint,
    pub environment_digest: EnvironmentDigest,
    pub input_artifacts: Vec<ArtifactRef>,
    pub output_artifacts: Vec<ArtifactRef>,
    pub effect: ExecutionEffect,
    pub mobility: Mobility,
}

impl ExecutionAttemptV2 {
    #[must_use]
    pub fn local_process(tool_invocation: ToolInvocationRef) -> Self {
        Self::local_process_with_environment(
            tool_invocation,
            EnvironmentDigest::NotCaptured {
                reason: EnvironmentNotCapturedReason::LocalProcessDigestUnavailable,
            },
        )
    }

    #[must_use]
    pub fn local_process_with_environment(
        tool_invocation: ToolInvocationRef,
        environment_digest: EnvironmentDigest,
    ) -> Self {
        Self::new_local(
            tool_invocation,
            ExecutionTarget::local(),
            environment_digest,
            ExecutionEffect {
                capability: Capability::Process,
                classification: EffectClassification::PotentiallySideEffecting,
            },
        )
    }

    #[must_use]
    pub fn local_workspace_read(tool_invocation: ToolInvocationRef) -> Self {
        Self::new_local(
            tool_invocation,
            ExecutionTarget::local_workspace_read(),
            EnvironmentDigest::NotCaptured {
                reason: WORKSPACE_READ_ENVIRONMENT_REASON,
            },
            ExecutionEffect {
                capability: Capability::WorkspaceRead,
                classification: EffectClassification::ReadOnly,
            },
        )
    }

    #[must_use]
    pub fn local_workspace_edit(tool_invocation: ToolInvocationRef) -> Self {
        Self::new_local(
            tool_invocation,
            ExecutionTarget::local_workspace_edit(),
            EnvironmentDigest::NotCaptured {
                reason: WORKSPACE_EDIT_ENVIRONMENT_REASON,
            },
            ExecutionEffect {
                capability: Capability::WorkspaceWrite,
                classification: EffectClassification::PotentiallySideEffecting,
            },
        )
    }

    fn new_local(
        tool_invocation: ToolInvocationRef,
        target: ExecutionTarget,
        environment_digest: EnvironmentDigest,
        effect: ExecutionEffect,
    ) -> Self {
        let target_required = target.target_ref.clone();
        Self {
            v: EXECUTION_ATTEMPT_V2,
            attempt_ref: AttemptRef {
                session_id: tool_invocation.session_id.clone(),
                run_id: tool_invocation.run_id.clone(),
                tool_started_sequence: tool_invocation.tool_started_sequence,
            },
            tool_invocation,
            target,
            placement_constraint: PlacementConstraint { target_required },
            environment_digest,
            input_artifacts: Vec::new(),
            output_artifacts: Vec::new(),
            effect,
            mobility: Mobility::Pinned,
        }
    }
}

#[cfg(test)]
mod tests;
