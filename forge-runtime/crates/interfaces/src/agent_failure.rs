use std::{error::Error, fmt};

use crate::{
    run_command,
    runtime_application::{HubError, RunError, RuntimeError},
    runtime_domain::{HubStoreError, RunStoreError},
};

#[derive(Clone, Copy, Debug)]
pub(super) enum SelectionField {
    Project,
    Session,
    Configuration,
}

#[derive(Clone, Copy, Debug)]
enum AgentSetupError {
    NotFound,
    Conflict,
    CorruptState,
    StoreUnavailable,
    SetupFailed,
    IdempotencyConflict(SelectionField),
    SessionSelection,
}

impl AgentSetupError {
    const fn code(self) -> &'static str {
        match self {
            Self::NotFound => "not_found",
            Self::Conflict => "conflict",
            Self::CorruptState => "corrupt_state",
            Self::StoreUnavailable => "store_unavailable",
            Self::SetupFailed => "agent_setup_failed",
            Self::IdempotencyConflict(_) => "idempotency_conflict",
            Self::SessionSelection => "session_selection_failed",
        }
    }
}

impl fmt::Display for AgentSetupError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        let message = match self {
            Self::NotFound => {
                "required local Hub state was not found; inspect the selected Project and session before retrying"
            }
            Self::Conflict => {
                "local Hub state conflicts with this request; inspect the selected Project, session, and idempotency key"
            }
            Self::CorruptState => {
                "store data is corrupt; inspect the local Hub state before retrying"
            }
            Self::StoreUnavailable => {
                "local Hub state is unavailable; check the state directory and its permissions"
            }
            Self::SetupFailed => "check the selected Project, session, and state directory",
            Self::IdempotencyConflict(field) => {
                let field = match field {
                    SelectionField::Project => "project",
                    SelectionField::Session => "session",
                    SelectionField::Configuration => "configuration",
                };
                return write!(
                    formatter,
                    "agent idempotency conflict: {field} differs from the existing Run"
                );
            }
            Self::SessionSelection => {
                return formatter
                    .write_str("selected session does not belong to the selected Project");
            }
        };
        write!(formatter, "agent setup failed ({}): {message}", self.code())
    }
}

impl Error for AgentSetupError {}

pub(super) fn idempotency_conflict(field: SelectionField) -> Box<dyn Error> {
    Box::new(AgentSetupError::IdempotencyConflict(field))
}

pub(super) fn session_selection_error() -> Box<dyn Error> {
    Box::new(AgentSetupError::SessionSelection)
}

// Storage decoders may embed journal content, scope strings, or identifiers in
// Display text. Only known content-free validation variants retain their detail.
// No storage error Display text or source chain crosses this boundary.
pub(super) fn stable_setup_error(error: Box<dyn Error>) -> Box<dyn Error> {
    if error.is::<AgentSetupError>() || safe_validation_error(error.as_ref()) {
        return error;
    }
    let failure = error
        .downcast_ref::<RunError>()
        .and_then(|error| match error {
            RunError::Store(store) => Some(run_store_setup_error(store)),
            _ => None,
        })
        .or_else(|| {
            error
                .downcast_ref::<HubError>()
                .and_then(|error| match error {
                    HubError::Store(store) => Some(hub_store_setup_error(store)),
                    _ => None,
                })
        })
        .or_else(|| {
            error
                .downcast_ref::<RunStoreError>()
                .map(run_store_setup_error)
        })
        .or_else(|| {
            error
                .downcast_ref::<HubStoreError>()
                .map(hub_store_setup_error)
        })
        .unwrap_or(AgentSetupError::SetupFailed);
    Box::new(failure)
}

fn safe_validation_error(error: &(dyn Error + 'static)) -> bool {
    let run = matches!(
        error.downcast_ref::<RunError>(),
        Some(
            RunError::Empty { .. }
                | RunError::TooLong { .. }
                | RunError::OutOfRange { .. }
                | RunError::NotCompleted
                | RunError::RestartSourceNotTerminal
                | RunError::RestartIdempotencyConflict
                | RunError::ReservedRestartRunId
                | RunError::BranchParentNotTerminal
                | RunError::BranchIdempotencyConflict
                | RunError::ReservedBranchRunId
        )
    );
    let hub = matches!(
        error.downcast_ref::<HubError>(),
        Some(
            HubError::Empty { .. }
                | HubError::TooLong { .. }
                | HubError::InvalidCharacters { .. }
                | HubError::OutOfRange { .. }
                | HubError::UnsupportedGroupRunVersion { .. }
                | HubError::UnsupportedGroupExecutionVersion { .. }
                | HubError::GroupRunCreationTimeOutOfRange
                | HubError::GroupExecutionCreationTimeOutOfRange
                | HubError::InvalidProjectPath
        )
    );
    run || hub
}

fn run_store_setup_error(error: &RunStoreError) -> AgentSetupError {
    match error {
        RunStoreError::NotFound { .. } => AgentSetupError::NotFound,
        RunStoreError::Conflict { .. } => AgentSetupError::Conflict,
        RunStoreError::Corrupt { .. } => AgentSetupError::CorruptState,
        RunStoreError::Unavailable { .. } => AgentSetupError::StoreUnavailable,
    }
}

fn hub_store_setup_error(error: &HubStoreError) -> AgentSetupError {
    match error {
        HubStoreError::NotFound { .. } => AgentSetupError::NotFound,
        HubStoreError::Conflict { .. } => AgentSetupError::Conflict,
        HubStoreError::Corrupt { .. } => AgentSetupError::CorruptState,
        HubStoreError::Unavailable { .. } => AgentSetupError::StoreUnavailable,
    }
}

pub(crate) fn error_code(error: &(dyn Error + 'static)) -> &'static str {
    if let Some(error) = error.downcast_ref::<crate::changes::ReviewError>() {
        return error.0;
    }
    if let Some(error) = error.downcast_ref::<crate::agent_acceptance::PreflightError>() {
        return error.0;
    }
    if let Some(error) = error.downcast_ref::<crate::agent_response_schema::SchemaSelectionError>()
    {
        return error.code();
    }
    error
        .downcast_ref::<AgentExecutionError>()
        .map(|error| error.code)
        .or_else(|| {
            error
                .downcast_ref::<AgentSetupError>()
                .map(|error| error.code())
        })
        .unwrap_or("agent_setup_failed")
}

#[derive(Debug)]
struct AgentExecutionError {
    code: &'static str,
}

impl fmt::Display for AgentExecutionError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        if self.code == "explicit_resume_required" {
            return formatter.write_str(
                "agent replay is incomplete; explicit run resume is required after inspection",
            );
        }
        if self.code == "execution_conflict" {
            return formatter.write_str(
                "another Run is executing for this Hub; inspect the announced durable Run and continue it with explicit run resume",
            );
        }
        write!(
            formatter,
            "agent execution failed ({}); inspect the durable Run with run list and run explain",
            self.code
        )
    }
}

impl Error for AgentExecutionError {}

pub(super) fn stable_execution_error(error: Box<dyn Error>) -> Box<dyn Error> {
    let code = error
        .downcast_ref::<run_command::SeededAgentReplayError>()
        .map(run_command::SeededAgentReplayError::code)
        .or_else(|| error.downcast_ref::<RuntimeError>().map(RuntimeError::code))
        .or_else(|| {
            error.downcast_ref::<RunError>().and_then(|error| {
                matches!(error, RunError::ResponseSchema).then_some("response_schema_invalid")
            })
        })
        .or_else(|| {
            error.downcast_ref::<RunStoreError>().and_then(|error| {
                matches!(error, RunStoreError::Conflict { .. }).then_some("execution_conflict")
            })
        })
        .unwrap_or("agent_execution_failed");
    drop(error);
    Box::new(AgentExecutionError { code })
}

#[cfg(test)]
#[path = "agent_failure_tests.rs"]
mod tests;
