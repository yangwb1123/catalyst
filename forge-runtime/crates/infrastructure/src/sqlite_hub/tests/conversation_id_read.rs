use std::{fs, path::Path};

use rusqlite::{Connection, StatementStatus, params};
use tempfile::TempDir;

use crate::{
    runtime_domain::{Conversation, ConversationOwner, ConversationScope, HubStore, HubStoreError},
    sqlite_hub::SqliteHubStore,
};

use super::conversation_by_id_with_observer;

#[test]
fn conversation_lookup_returns_exact_metadata_for_every_scope() {
    let (_root, store, global) = fixture();
    let project = store
        .open_project(Path::new("/workspace/selected"))
        .unwrap();
    let group = store
        .create_group("Selected group", "selected-group")
        .unwrap();
    let project_conversation = store
        .create_conversation(
            &ConversationScope::Project(project.id),
            "Project conversation",
            "selected-project-conversation",
        )
        .unwrap();
    let group_conversation = store
        .create_conversation(
            &ConversationScope::Group(group.id),
            "Group conversation",
            "selected-group-conversation",
        )
        .unwrap();

    for conversation in [global, project_conversation, group_conversation] {
        assert_eq!(
            store.conversation_by_id(&conversation.id).unwrap(),
            Some(conversation)
        );
    }
}

#[test]
fn conversation_lookup_is_binary_exact_without_case_or_prefix_matching() {
    let (_root, store, conversation) = fixture();
    for missing in [
        conversation.id.to_uppercase(),
        conversation.id[..conversation.id.len() - 1].into(),
        format!("{}-extra", conversation.id),
        "missing-conversation".into(),
    ] {
        assert_eq!(store.conversation_by_id(&missing).unwrap(), None);
    }
    assert_eq!(
        store.conversation_by_id(&conversation.id).unwrap(),
        Some(conversation)
    );
}

#[test]
fn conversation_lookup_keeps_owner_bound_metadata_compatible() {
    let (_root, store, _global) = fixture();
    let owner = ConversationOwner {
        issuer: "https://issuer.example".into(),
        subject: "selected-owner".into(),
        tenant_id: "selected-tenant".into(),
    };
    let conversation = store
        .create_owned_conversation(
            &owner,
            &ConversationScope::Global,
            "Owner-bound conversation",
            "owned-conversation",
        )
        .unwrap();
    assert!(matches!(
        store.local_conversation_import_source(&conversation.id),
        Err(HubStoreError::Conflict { .. })
    ));
    assert_eq!(
        store.conversation_by_id(&conversation.id).unwrap(),
        Some(conversation)
    );
}

#[test]
fn conversation_lookup_rejects_corrupt_selected_metadata() {
    for assignment in [
        "title=zeroblob(1024)",
        "created_at_ms='invalid-timestamp'",
        "updated_at_ms='invalid-timestamp'",
        "scope_kind='invalid-scope'",
        "scope_id='invalid-global-scope'",
    ] {
        let (root, _store, conversation) = fixture();
        let database = root.path().join("hub.sqlite3");
        let connection = Connection::open(&database).unwrap();
        connection
            .execute_batch("PRAGMA ignore_check_constraints=ON")
            .unwrap();
        connection
            .execute(
                &format!("UPDATE conversations SET {assignment} WHERE id=?1"),
                [&conversation.id],
            )
            .unwrap();
        drop(connection);
        let reader = SqliteHubStore::open_existing_current_live_read_only(database).unwrap();
        assert!(matches!(
            reader.conversation_by_id(&conversation.id),
            Err(HubStoreError::Corrupt { .. })
        ));
    }
}

#[test]
fn conversation_lookup_ignores_unrelated_metadata_corruption() {
    for poison in [
        "INSERT INTO projects(id,name,canonical_path,created_at_ms)
         VALUES('unrelated',zeroblob(1048576),'/unrelated',0)",
        "INSERT INTO groups(id,name,idempotency_key,created_at_ms)
         VALUES('unrelated',zeroblob(1048576),'unrelated',0)",
        "INSERT INTO conversations(id,scope_kind,title,idempotency_key,created_at_ms,updated_at_ms)
         VALUES('unrelated','global',zeroblob(1048576),'unrelated',0,0)",
    ] {
        let (root, _store, conversation) = fixture();
        let database = root.path().join("hub.sqlite3");
        Connection::open(&database)
            .unwrap()
            .execute_batch(poison)
            .unwrap();
        let reader = SqliteHubStore::open_existing_current_live_read_only(database).unwrap();
        assert!(matches!(
            reader.snapshot(&ConversationScope::Global),
            Err(HubStoreError::Corrupt { .. })
        ));
        assert_eq!(
            reader.conversation_by_id(&conversation.id).unwrap(),
            Some(conversation)
        );
        assert_eq!(reader.conversation_by_id("missing").unwrap(), None);
    }
}

#[test]
fn conversation_lookup_does_not_decode_selected_or_unrelated_prompts() {
    let (root, store, conversation) = fixture();
    let unrelated = store
        .create_conversation(&ConversationScope::Global, "Unrelated", "unrelated")
        .unwrap();
    for selected in [&conversation, &unrelated] {
        store
            .append_prompt(&selected.id, "user", "Prompt", &selected.id)
            .unwrap();
    }
    let conversation = store.conversation_by_id(&conversation.id).unwrap().unwrap();
    let database = root.path().join("hub.sqlite3");
    Connection::open(&database)
        .unwrap()
        .execute("UPDATE prompts SET content=zeroblob(1048576)", [])
        .unwrap();
    let reader = SqliteHubStore::open_existing_current_live_read_only(database).unwrap();
    assert!(matches!(
        reader.list_prompts(None, 10),
        Err(HubStoreError::Corrupt { .. })
    ));
    assert_eq!(
        reader.conversation_by_id(&conversation.id).unwrap(),
        Some(conversation)
    );
    assert_eq!(reader.conversation_by_id("missing").unwrap(), None);
}

#[test]
fn conversation_lookup_on_read_only_store_neither_creates_nor_writes() {
    let (root, _store, conversation) = fixture();
    let database = root.path().join("hub.sqlite3");
    let before = fs::read(&database).unwrap();
    let reader = SqliteHubStore::open_existing_current_read_only(&database).unwrap();
    assert_eq!(
        reader.conversation_by_id(&conversation.id).unwrap(),
        Some(conversation.clone())
    );
    assert_eq!(reader.conversation_by_id("missing").unwrap(), None);
    assert_eq!(
        reader
            .list_conversations(&ConversationScope::Global)
            .unwrap(),
        [conversation]
    );
    assert_eq!(fs::read(&database).unwrap(), before);
    assert_eq!(fs::read_dir(root.path()).unwrap().count(), 1);
}

#[test]
fn conversation_lookup_seeks_without_scanning_unrelated_conversations() {
    let (_root, store, conversation) = fixture();
    let mut connection = store.connect().unwrap();
    let (found_before, hit_before) = measure_lookup(&connection, &conversation.id);
    let (absent_before, miss_before) = measure_lookup(&connection, "missing");
    assert_eq!(found_before, Some(conversation.clone()));
    assert_eq!(absent_before, None);

    insert_unrelated_conversations(&mut connection);
    let (found_after, hit_after) = measure_lookup(&connection, &conversation.id);
    let (absent_after, miss_after) = measure_lookup(&connection, "missing");
    assert_eq!(found_after, found_before);
    assert_eq!(absent_after, absent_before);
    assert_eq!(hit_after, hit_before);
    assert_eq!(miss_after, miss_before);
    eprintln!(
        "Conversation lookup VM steps: hit {hit_before} -> {hit_after}, \
         miss {miss_before} -> {miss_after}"
    );
}

fn measure_lookup(connection: &Connection, id: &str) -> (Option<Conversation>, i32) {
    let mut vm_steps = 0;
    let conversation = conversation_by_id_with_observer(connection, id, |statement| {
        vm_steps = statement.get_status(StatementStatus::VmStep);
        assert_eq!(statement.get_status(StatementStatus::FullscanStep), 0);
    })
    .unwrap();
    assert!(vm_steps > 0);
    (conversation, vm_steps)
}

fn insert_unrelated_conversations(connection: &mut Connection) {
    let transaction = connection.transaction().unwrap();
    for index in 0..4096 {
        transaction
            .execute(
                "INSERT INTO conversations
                 (id,scope_kind,title,idempotency_key,created_at_ms,updated_at_ms)
                 VALUES(?1,'global',?1,?1,0,0)",
                params![format!("unrelated-{index:04}")],
            )
            .unwrap();
    }
    transaction.commit().unwrap();
}

fn fixture() -> (TempDir, SqliteHubStore, Conversation) {
    let root = TempDir::new().unwrap();
    let store = SqliteHubStore::open(root.path().join("hub.sqlite3")).unwrap();
    let conversation = store
        .create_conversation(&ConversationScope::Global, "Selected", "selected")
        .unwrap();
    (root, store, conversation)
}
