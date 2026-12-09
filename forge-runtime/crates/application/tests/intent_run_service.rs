use std::{
    collections::VecDeque,
    sync::{Arc, Mutex},
};

use forge_runtime_application::IntentRunService;
use forge_runtime_domain::{
    BeginRunDisposition, BeginRunResult, BoundRunPrompt, ConversationOwner, IntentRunStore,
    LocalIntentCancellation, LocalIntentExplanation, LocalIntentPage, LocalIntentPageRequest,
    LocalIntentRunProfile, LocalIntentSelection, LocalIntentSummary, PendingRunIntentCursor,
    PrepareIntentRun, PreparedIntentRun, RunExecution, RunExecutionCheck, RunLimits, RunProvider,
    RunRecord, RunStoreError,
};

#[derive(Default)]
struct SpyStore {
    requests: Mutex<Vec<PrepareIntentRun>>,
    pages: Mutex<Vec<LocalIntentPageRequest>>,
    selections: Mutex<Vec<LocalIntentSelection>>,
    execution_checks: Mutex<Vec<(PrepareIntentRun, String)>>,
    execution_results: Mutex<VecDeque<Result<(), RunStoreError>>>,
    failure: Option<RunStoreError>,
}

impl IntentRunStore for SpyStore {
    fn check_intent_run_execution(
        &self,
        request: &PrepareIntentRun,
        run_id: &str,
    ) -> Result<(), RunStoreError> {
        self.execution_checks
            .lock()
            .unwrap()
            .push((request.clone(), run_id.into()));
        self.execution_results
            .lock()
            .unwrap()
            .pop_front()
            .unwrap_or(Ok(()))
    }

    fn list_local_intents(
        &self,
        request: &LocalIntentPageRequest,
    ) -> Result<LocalIntentPage, RunStoreError> {
        self.pages.lock().unwrap().push(request.clone());
        Err(self.operation_error())
    }

    fn observe_local_intent(
        &self,
        request: &LocalIntentSelection,
    ) -> Result<LocalIntentSummary, RunStoreError> {
        self.selections.lock().unwrap().push(request.clone());
        Err(self.operation_error())
    }

    fn explain_local_intent(
        &self,
        request: &LocalIntentSelection,
    ) -> Result<LocalIntentExplanation, RunStoreError> {
        self.selections.lock().unwrap().push(request.clone());
        Err(self.operation_error())
    }

    fn cancel_local_intent(
        &self,
        request: &LocalIntentSelection,
    ) -> Result<LocalIntentCancellation, RunStoreError> {
        self.selections.lock().unwrap().push(request.clone());
        Err(self.operation_error())
    }

    fn prepare_intent_run(
        &self,
        request: &PrepareIntentRun,
    ) -> Result<PreparedIntentRun, RunStoreError> {
        self.requests
            .lock()
            .expect("requests")
            .push(request.clone());
        if let Some(error) = &self.failure {
            return Err(error.clone());
        }
        Ok(PreparedIntentRun {
            intent_id: request.intent_id.clone(),
            result: BeginRunResult {
                v: 1,
                disposition: BeginRunDisposition::Created,
                run: RunRecord {
                    v: 1,
                    run_id: "run-1".into(),
                    conversation_id: "conversation-1".into(),
                    prompt_id: "prompt-1".into(),
                    project_id: request.project_id.clone(),
                    execution: request.profile.execution.clone(),
                    protocol_version: 1,
                    created_at_ms: 1,
                },
                prompt: BoundRunPrompt {
                    v: 1,
                    prompt_id: "prompt-1".into(),
                    conversation_id: "conversation-1".into(),
                    content: "Read the project".into(),
                    created_at_ms: 1,
                },
            },
        })
    }
}

impl SpyStore {
    fn operation_error(&self) -> RunStoreError {
        self.failure
            .clone()
            .unwrap_or_else(|| RunStoreError::Unavailable {
                message: "spy fault".into(),
            })
    }
}

fn request() -> PrepareIntentRun {
    PrepareIntentRun {
        owner: ConversationOwner {
            issuer: "https://issuer.example".into(),
            subject: "owner".into(),
            tenant_id: "tenant".into(),
        },
        intent_id: "intent-1".into(),
        project_id: "project-1".into(),
        profile: LocalIntentRunProfile {
            v: 1,
            profile_id: "read-v1".into(),
            execution: RunExecution {
                provider: RunProvider::DeterministicRead {
                    path: "README.md".into(),
                },
                system_prompt: "Read the declared file.".into(),
                allowed_read_paths: vec!["README.md".into()],
                limits: RunLimits::default(),
            },
        },
    }
}

#[test]
fn invalid_local_identity_or_profile_never_calls_storage() {
    let store = Arc::new(SpyStore::default());
    let service = IntentRunService::new(store.clone());
    for field in 0..5 {
        let mut input = request();
        match field {
            0 => input.owner.issuer.clear(),
            1 => input.owner.subject = "owner\nother".into(),
            2 => input.owner.tenant_id = "a".repeat(257),
            3 => input.intent_id = "a".repeat(129),
            _ => input.project_id = " project-1".into(),
        }
        assert!(service.prepare(&input).is_err());
    }
    let mut input = request();
    input.profile.v = 2;
    assert!(service.prepare(&input).is_err());
    assert!(store.requests.lock().expect("requests").is_empty());
}

#[test]
fn valid_preparation_preserves_every_trusted_input() {
    let store = Arc::new(SpyStore::default());
    let service = IntentRunService::new(store.clone());
    let input = request();
    let result = service.prepare(&input).expect("prepare");
    assert_eq!(result.intent_id, input.intent_id);
    assert_eq!(result.result.run.execution, input.profile.execution);
    assert_eq!(
        store.requests.lock().expect("requests").as_slice(),
        &[input]
    );
}

#[test]
fn opaque_owner_boundary_spaces_are_preserved_exactly() {
    let store = Arc::new(SpyStore::default());
    let service = IntentRunService::new(store.clone());
    let mut input = request();
    input.owner.issuer = " https://issuer.example ".into();
    input.owner.subject = " owner ".into();
    input.owner.tenant_id = " tenant ".into();

    service.prepare(&input).expect("opaque owner is valid");

    assert_eq!(
        store.requests.lock().expect("requests").as_slice(),
        &[input]
    );
}

#[test]
fn whitespace_only_owner_components_are_rejected_before_storage() {
    let store = Arc::new(SpyStore::default());
    let service = IntentRunService::new(store.clone());
    for whitespace in ["   ", "\u{2003}"] {
        for field in 0..3 {
            let mut input = request();
            match field {
                0 => input.owner.issuer = whitespace.into(),
                1 => input.owner.subject = whitespace.into(),
                _ => input.owner.tenant_id = whitespace.into(),
            }
            assert!(service.prepare(&input).is_err());
        }
    }
    assert!(store.requests.lock().expect("requests").is_empty());
}

#[test]
fn store_failure_is_preserved_without_retry() {
    let error = RunStoreError::Unavailable {
        message: "test fault".into(),
    };
    let store = Arc::new(SpyStore {
        failure: Some(error.clone()),
        ..SpyStore::default()
    });
    let service = IntentRunService::new(store.clone());
    assert_eq!(service.prepare(&request()), Err(error));
    assert_eq!(store.requests.lock().expect("requests").len(), 1);
}

fn selection() -> LocalIntentSelection {
    let request = request();
    LocalIntentSelection {
        owner: request.owner,
        project_id: request.project_id,
        intent_id: request.intent_id,
    }
}

#[test]
fn queue_validation_rejects_invalid_pages_before_storage() {
    let store = Arc::new(SpyStore::default());
    let service = IntentRunService::new(store.clone());
    let selection = selection();
    let mut page = LocalIntentPageRequest {
        owner: selection.owner,
        project_id: selection.project_id,
        before: None,
        limit: 25,
    };
    for limit in [0, 26, usize::MAX] {
        page.limit = limit;
        assert!(service.list(&page).is_err());
    }
    page.limit = 25;
    for cursor in [
        PendingRunIntentCursor {
            submitted_at_ms: u64::MAX,
            intent_id: "i".into(),
        },
        PendingRunIntentCursor {
            submitted_at_ms: 0,
            intent_id: String::new(),
        },
    ] {
        page.before = Some(cursor);
        assert!(service.list(&page).is_err());
    }
    assert!(store.pages.lock().unwrap().is_empty());
}

#[test]
fn cancel_observe_and_explain_preserve_opaque_owner_and_exact_errors_without_retry() {
    let store = Arc::new(SpyStore::default());
    let service = IntentRunService::new(store.clone());
    let mut selection = selection();
    selection.owner.subject = " account ".into();
    assert_eq!(service.cancel(&selection), Err(store.operation_error()));
    assert_eq!(service.observe(&selection), Err(store.operation_error()));
    assert_eq!(service.explain(&selection), Err(store.operation_error()));
    assert_eq!(
        *store.selections.lock().unwrap(),
        vec![selection.clone(), selection.clone(), selection]
    );
}

#[test]
fn invalid_selection_never_reaches_queue_cancel_or_explain_storage() {
    let store = Arc::new(SpyStore::default());
    let service = IntentRunService::new(store.clone());
    for field in 0..3 {
        let mut selection = selection();
        match field {
            0 => selection.owner.subject = "\n".into(),
            1 => selection.intent_id = "i".repeat(129),
            _ => selection.project_id.clear(),
        }
        assert!(service.observe(&selection).is_err());
        assert!(service.cancel(&selection).is_err());
        assert!(service.explain(&selection).is_err());
    }
    assert!(store.selections.lock().unwrap().is_empty());
}

#[test]
fn execution_check_validates_locally_and_does_not_authorize_when_constructed() {
    let store = Arc::new(SpyStore::default());
    let service = IntentRunService::new(store.clone());
    let input = request();
    let check = service
        .execution_check(input.clone(), "run-1".into())
        .unwrap();
    assert!(store.execution_checks.lock().unwrap().is_empty());
    assert_eq!(check.failure(), None);
    check.check().unwrap();
    assert_eq!(
        *store.execution_checks.lock().unwrap(),
        vec![(input, "run-1".into())]
    );
}

#[test]
fn invalid_execution_check_inputs_never_reach_storage() {
    let store = Arc::new(SpyStore::default());
    let service = IntentRunService::new(store.clone());
    for run_id in [String::new(), " run-1".into(), "r".repeat(129)] {
        assert!(service.execution_check(request(), run_id).is_err());
    }
    let mut input = request();
    input.profile.v = 2;
    assert!(service.execution_check(input, "run-1".into()).is_err());
    let mut input = request();
    input.owner.subject.clear();
    assert!(service.execution_check(input, "run-1".into()).is_err());
    assert!(store.execution_checks.lock().unwrap().is_empty());
}

#[test]
fn execution_check_latches_the_first_failure_without_rechecking_or_revival() {
    let store = Arc::new(SpyStore::default());
    let failure = RunStoreError::Unavailable {
        message: "storage disconnected".into(),
    };
    store
        .execution_results
        .lock()
        .unwrap()
        .extend([Ok(()), Err(failure.clone()), Ok(())]);
    let check = IntentRunService::new(store.clone())
        .execution_check(request(), "run-1".into())
        .unwrap();
    check.check().unwrap();
    assert_eq!(check.failure(), None);
    assert_eq!(check.check(), Err(failure.clone()));
    assert_eq!(check.failure(), Some(failure.clone()));
    let workers: Vec<_> = (0..4)
        .map(|_| {
            let check = check.clone();
            std::thread::spawn(move || check.check())
        })
        .collect();
    for worker in workers {
        assert_eq!(worker.join().unwrap(), Err(failure.clone()));
    }
    assert_eq!(store.execution_checks.lock().unwrap().len(), 2);
    assert_eq!(store.execution_results.lock().unwrap().len(), 1);
}
