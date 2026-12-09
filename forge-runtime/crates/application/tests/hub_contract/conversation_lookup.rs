use std::path::Path;

use forge_runtime_application::{HubError, HubField, HubService, MAX_ENTITY_ID_BYTES};
use forge_runtime_domain::{ConversationScope, HubStore};

use super::hub_support::MemoryHubStore;

#[test]
fn session_lookup_returns_exact_metadata_across_scopes_without_mutation() {
    let store = MemoryHubStore::shared();
    let service = HubService::new(store.clone());
    let project = service
        .open_project(Path::new("/workspace/project"))
        .unwrap();
    let group = service.create_group("Group", "lookup-group").unwrap();
    let scopes = [
        ConversationScope::Global,
        ConversationScope::Project(project.id),
        ConversationScope::Group(group.id),
    ];
    for (index, scope) in scopes.iter().enumerate() {
        let conversation = service
            .create_session(scope, "Session", &format!("lookup-session-{index}"))
            .unwrap();
        let before = store.snapshot_at_cursor().unwrap();
        assert_eq!(
            service.session_by_id(&conversation.id).unwrap(),
            Some(conversation.clone())
        );
        for missing in [
            conversation.id.to_uppercase(),
            conversation.id[..conversation.id.len() - 1].to_owned(),
            format!("{}-suffix", conversation.id),
            format!(" {} ", conversation.id),
            "missing-conversation".into(),
        ] {
            assert_eq!(service.session_by_id(&missing).unwrap(), None);
        }
        assert_eq!(store.snapshot_at_cursor().unwrap(), before);
        assert!(store.list_prompts(None, 1).unwrap().is_empty());
    }
}

#[test]
fn session_lookup_reuses_id_validation_without_creating_rows() {
    let store = MemoryHubStore::shared();
    let service = HubService::new(store.clone());
    let before = store.snapshot_at_cursor().unwrap();
    for invalid in ["", " ", "\t\n"] {
        assert!(matches!(
            service.session_by_id(invalid),
            Err(HubError::Empty {
                field: HubField::ConversationId
            })
        ));
    }
    assert!(matches!(
        service.session_by_id(&"x".repeat(MAX_ENTITY_ID_BYTES + 1)),
        Err(HubError::TooLong {
            field: HubField::ConversationId,
            max_bytes: MAX_ENTITY_ID_BYTES
        })
    ));
    assert_eq!(service.session_by_id("missing").unwrap(), None);
    assert_eq!(store.snapshot_at_cursor().unwrap(), before);
    assert!(store.list_prompts(None, 1).unwrap().is_empty());
}

#[test]
fn session_lookup_adds_no_selected_metadata_byte_budget() {
    let store = MemoryHubStore::shared();
    let conversation = store
        .create_conversation(
            &ConversationScope::Global,
            &"large stored title".repeat(1_024),
            "large-lookup-title",
        )
        .unwrap();
    let service = HubService::new(store);
    assert_eq!(
        service.session_by_id(&conversation.id).unwrap(),
        Some(conversation)
    );
}
