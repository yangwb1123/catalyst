use std::{error::Error, fmt};

use super::*;
use crate::runtime_application::{HubField, RunField};
use crate::runtime_domain::{HubEntity, RunEntity};

const PRIVATE: &str = "private-stored-content-\u{1b}[31m\nmarker";

#[test]
fn direct_and_wrapped_run_failures_have_content_free_categories() {
    let cases = [
        (
            RunStoreError::NotFound {
                entity: RunEntity::Run,
                id: PRIVATE.into(),
            },
            "not_found",
        ),
        (
            RunStoreError::Conflict {
                entity: RunEntity::Run,
                message: PRIVATE.into(),
            },
            "conflict",
        ),
        (
            RunStoreError::Corrupt {
                message: PRIVATE.into(),
            },
            "corrupt_state",
        ),
        (
            RunStoreError::Unavailable {
                message: PRIVATE.into(),
            },
            "store_unavailable",
        ),
    ];
    for (error, code) in cases {
        assert_setup_category(Box::new(error.clone()), code);
        assert_setup_category(Box::new(RunError::Store(error)), code);
    }
}

#[test]
fn direct_and_wrapped_hub_failures_have_content_free_categories() {
    let cases = [
        (
            HubStoreError::NotFound {
                entity: HubEntity::Conversation,
                id: PRIVATE.into(),
            },
            "not_found",
        ),
        (
            HubStoreError::Conflict {
                entity: HubEntity::Conversation,
                message: PRIVATE.into(),
            },
            "conflict",
        ),
        (
            HubStoreError::Corrupt {
                message: PRIVATE.into(),
            },
            "corrupt_state",
        ),
        (
            HubStoreError::Unavailable {
                message: PRIVATE.into(),
            },
            "store_unavailable",
        ),
    ];
    for (error, code) in cases {
        assert_setup_category(Box::new(error.clone()), code);
        assert_setup_category(Box::new(HubError::Store(error)), code);
    }
}

fn assert_setup_category(error: Box<dyn Error>, code: &str) {
    let error = stable_setup_error(error);
    assert_eq!(error_code(error.as_ref()), code);
    let detail = error.to_string();
    assert!(detail.starts_with(&format!("agent setup failed ({code}):")));
    assert!(!detail.contains("private-stored-content"), "{detail}");
    assert!(!detail.contains("durable Run"), "{detail}");
    assert!(error.source().is_none());
}

#[test]
fn unknown_setup_errors_are_never_formatted_or_chained() {
    #[derive(Debug)]
    struct PrivateFailure;
    impl fmt::Display for PrivateFailure {
        fn fmt(&self, _: &mut fmt::Formatter<'_>) -> fmt::Result {
            panic!("private setup error must never be formatted")
        }
    }
    impl Error for PrivateFailure {
        fn source(&self) -> Option<&(dyn Error + 'static)> {
            panic!("private setup error chain must never be traversed")
        }
    }
    assert_setup_category(Box::new(PrivateFailure), "agent_setup_failed");
}

#[test]
fn safe_validation_detail_and_typed_selection_guidance_survive_setup_mapping() {
    let invalid_session = stable_setup_error(Box::new(HubError::TooLong {
        field: HubField::ConversationId,
        max_bytes: 128,
    }));
    assert_eq!(
        invalid_session.to_string(),
        "ConversationId exceeds the 128-byte limit"
    );
    let invalid_key = stable_setup_error(Box::new(RunError::Empty {
        field: RunField::IdempotencyKey,
    }));
    assert_eq!(invalid_key.to_string(), "IdempotencyKey must not be empty");
    let conflict = stable_setup_error(idempotency_conflict(SelectionField::Configuration));
    assert_eq!(error_code(conflict.as_ref()), "idempotency_conflict");
    assert_eq!(
        conflict.to_string(),
        "agent idempotency conflict: configuration differs from the existing Run"
    );
    let selected = stable_setup_error(session_selection_error());
    assert_eq!(error_code(selected.as_ref()), "session_selection_failed");
    assert!(
        selected
            .to_string()
            .contains("does not belong to the selected Project")
    );
}

#[test]
fn execution_errors_keep_existing_static_diagnostics_without_private_sources() {
    let error = stable_execution_error(Box::new(RuntimeError::Protocol(PRIVATE.into())));
    assert_eq!(error_code(error.as_ref()), "model_protocol_error");
    assert_eq!(
        error.to_string(),
        "agent execution failed (model_protocol_error); inspect the durable Run with run list and run explain"
    );
    assert!(error.source().is_none());
    let error = stable_execution_error(Box::new(RunStoreError::Conflict {
        entity: RunEntity::Run,
        message: PRIVATE.into(),
    }));
    assert_eq!(error_code(error.as_ref()), "execution_conflict");
    assert!(
        error
            .to_string()
            .starts_with("another Run is executing for this Hub;")
    );
}

#[test]
fn response_schema_failures_keep_the_same_private_execution_code() {
    for error in [
        Box::new(RuntimeError::ResponseSchema) as Box<dyn Error>,
        Box::new(RunError::ResponseSchema),
    ] {
        let error = stable_execution_error(error);
        assert_eq!(error_code(error.as_ref()), "response_schema_invalid");
        assert_eq!(
            error.to_string(),
            "agent execution failed (response_schema_invalid); inspect the durable Run with run list and run explain"
        );
        assert!(error.source().is_none());
    }
}
