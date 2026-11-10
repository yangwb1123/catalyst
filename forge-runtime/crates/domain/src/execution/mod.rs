//! Pure execution-domain values.

pub mod attempt;
pub mod attempt_lifecycle;
pub mod fabric;
pub mod run_attempt_lease_dispatch_preflight;
pub mod runner_attempt_boundary;

// Compatibility paths retain the same type identity. Runner protocol definitions
// belong to the independent pure crate; Runner-only consumers import it directly.
pub use forge_runner_domain::{
    lease, prompt_append_receipt, reconciliation, runner_command, runner_execution_intent,
    session_runner_receipt, session_runner_receipt_history,
    session_runner_reconciliation_projection,
};

#[cfg(test)]
mod attempt_lifecycle_contract;
#[cfg(test)]
mod run_attempt_lease_dispatch_preflight_contract;
#[cfg(test)]
mod runner_attempt_boundary_contract;
