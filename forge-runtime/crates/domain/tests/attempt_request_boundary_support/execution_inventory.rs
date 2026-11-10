// Reviewed through 29b6356: these siblings consume supplied values and the
// Platform Core state graph, never AttemptRequest or AttemptLifecycle. Every
// source remains subject to the workspace consumer scan; this is no exemption.
pub(super) const REVIEWED_LEAVES: &[&str] = &[
    "attempt",
    "fabric",
    "lease",
    "prompt_append_receipt",
    "reconciliation",
    "run_attempt_lease_dispatch_preflight",
    "runner_attempt_boundary",
    "runner_command",
    "runner_execution_intent",
    "session_runner_receipt",
    "session_runner_receipt_history",
    "session_runner_reconciliation_projection",
];

// Keep this independent of the live source: new exports, re-exports, consumers
// and test registrations require review even at the existing module path.
pub(super) const DECLARATIONS: &str = "
pub mod attempt;
pub mod attempt_lifecycle;
pub mod fabric;
pub mod run_attempt_lease_dispatch_preflight;
pub mod runner_attempt_boundary;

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
";
