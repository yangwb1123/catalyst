use std::error::Error;

use forge_runtime_application::RuntimeError;
use forge_runtime_domain::RunStoreError;

// Input and journal decoders can include private strings in their errors.
// Every local Intent operation reports only a fixed category, never Display
// text or an error source chain. Keep runtime's existing static codes too.
pub(super) fn error_code(error: &(dyn Error + 'static)) -> &'static str {
    if let Some(runtime) = error.downcast_ref::<RuntimeError>() {
        return runtime.code();
    }
    match error.downcast_ref::<RunStoreError>() {
        Some(RunStoreError::NotFound { .. }) => "not_found",
        Some(RunStoreError::Conflict { .. }) => "conflict",
        Some(RunStoreError::Corrupt { .. }) => "corrupt_state",
        Some(RunStoreError::Unavailable { .. }) => "store_unavailable",
        None => "input_or_store_unavailable",
    }
}
