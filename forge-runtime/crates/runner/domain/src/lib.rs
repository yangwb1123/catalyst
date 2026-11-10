//! Pure Runner command, lease, receipt, and reconciliation contracts.
//!
//! These values consume supplied declarations only. This crate has no Runtime
//! Hub, Attempt lifecycle, clock, storage, provider, or transport dependency.

pub mod lease;
pub mod prompt_append_receipt;
pub mod reconciliation;
pub mod runner_command;
pub mod runner_execution_intent;
pub mod session_runner_receipt;
pub mod session_runner_receipt_history;
pub mod session_runner_reconciliation_projection;

#[cfg(test)]
mod lease_checkpoint_contract;
#[cfg(test)]
mod reconciliation_contract;
#[cfg(test)]
mod runner_command_digest_vectors_tests;
#[cfg(test)]
mod runner_terminal_receipt_vectors_tests;
#[cfg(test)]
mod session_runner_receipt_vectors_tests;
