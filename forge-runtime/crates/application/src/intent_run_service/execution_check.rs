use std::sync::{Arc, Mutex};

use crate::runtime_domain::{IntentRunStore, PrepareIntentRun, RunExecutionCheck, RunStoreError};

/// A source-bound, fail-closed check for one explicitly selected local intent Run.
/// The first storage denial is retained, so a later check cannot revive this execution.
pub struct IntentRunExecutionCheck {
    store: Arc<dyn IntentRunStore>,
    request: PrepareIntentRun,
    run_id: String,
    failure: Mutex<Option<RunStoreError>>,
}

impl IntentRunExecutionCheck {
    pub(super) fn new(
        store: Arc<dyn IntentRunStore>,
        request: PrepareIntentRun,
        run_id: String,
    ) -> Self {
        Self {
            store,
            request,
            run_id,
            failure: Mutex::new(None),
        }
    }

    /// Returns the first failure without issuing another storage observation.
    #[must_use]
    pub fn failure(&self) -> Option<RunStoreError> {
        match self.failure.lock() {
            Ok(failure) => failure.clone(),
            Err(_) => Some(poisoned()),
        }
    }
}

impl RunExecutionCheck for IntentRunExecutionCheck {
    fn check(&self) -> Result<(), RunStoreError> {
        let mut failure = self.failure.lock().map_err(|_| poisoned())?;
        if let Some(error) = failure.as_ref() {
            return Err(error.clone());
        }
        let result = self
            .store
            .check_intent_run_execution(&self.request, &self.run_id);
        if let Err(error) = &result {
            *failure = Some(error.clone());
        }
        result
    }
}

fn poisoned() -> RunStoreError {
    RunStoreError::Unavailable {
        message: "local intent execution check is unavailable".into(),
    }
}
