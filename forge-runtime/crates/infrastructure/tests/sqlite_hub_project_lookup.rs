use std::{fs, path::Path};

use forge_runtime_domain::{ConversationScope, HubStore, HubStoreError, Project};
use forge_runtime_infrastructure::SqliteHubStore;
use rusqlite::Connection;
use tempfile::TempDir;

#[test]
fn project_lookup_reads_registered_identity_after_workspace_removal_without_writes() {
    let (root, store, project) = fixture();
    fs::remove_dir(&project.path).unwrap();
    let database = root.path().join("hub.sqlite3");
    let before = fs::read(&database).unwrap();
    let reader = SqliteHubStore::open_existing_current_live_read_only(&database).unwrap();

    assert_eq!(
        reader.project_by_path(&project.path).unwrap(),
        Some(project.clone())
    );
    let absent = root.path().canonicalize().unwrap().join("unregistered");
    assert_eq!(reader.project_by_path(&absent).unwrap(), None);
    assert!(!absent.exists());
    assert!(!project.path.exists());
    assert_eq!(fs::read(&database).unwrap(), before);
    assert_eq!(
        store.snapshot(&ConversationScope::Global).unwrap().projects,
        [project]
    );
}

#[test]
fn project_lookup_uses_exact_binary_paths_without_prefix_or_case_matching() {
    let (_root, store, project) = fixture();
    assert_eq!(
        store.project_by_path(&project.path).unwrap(),
        Some(project.clone())
    );
    let parent = project.path.parent().unwrap();
    for absent in [
        parent.join("Project"),
        parent.join("projec"),
        parent.join("project-extra"),
        project.path.join("child"),
        parent.to_path_buf(),
    ] {
        assert_eq!(store.project_by_path(&absent).unwrap(), None);
    }
}

#[test]
fn project_lookup_does_not_create_an_unregistered_project() {
    let root = TempDir::new().unwrap();
    let store = SqliteHubStore::open(root.path().join("hub.sqlite3")).unwrap();
    let absent = root.path().canonicalize().unwrap().join("absent");

    assert_eq!(store.project_by_path(&absent).unwrap(), None);
    assert!(!absent.exists());
    assert!(
        store
            .snapshot(&ConversationScope::Global)
            .unwrap()
            .projects
            .is_empty()
    );
}

#[test]
fn project_lookup_rejects_corruption_in_the_selected_project() {
    for assignment in ["name=zeroblob(1024)", "created_at_ms='invalid-timestamp'"] {
        let (root, _store, project) = fixture();
        let database = root.path().join("hub.sqlite3");
        Connection::open(&database)
            .unwrap()
            .execute(
                &format!("UPDATE projects SET {assignment} WHERE id=?1"),
                [&project.id],
            )
            .unwrap();
        let reader = SqliteHubStore::open_existing_current_live_read_only(database).unwrap();
        assert!(matches!(
            reader.project_by_path(&project.path),
            Err(HubStoreError::Corrupt { .. })
        ));
    }
}

#[test]
fn project_lookup_ignores_unrelated_project_group_and_conversation_corruption() {
    for poison in [
        "INSERT INTO projects(id,name,canonical_path,created_at_ms)
         VALUES('unrelated',zeroblob(1048576),'/unrelated',0)",
        "INSERT INTO groups(id,name,idempotency_key,created_at_ms)
         VALUES('unrelated',zeroblob(1048576),'unrelated',0)",
        "INSERT INTO conversations(id,scope_kind,title,idempotency_key,created_at_ms,updated_at_ms)
         VALUES('unrelated','global',zeroblob(1048576),'unrelated',0,0)",
    ] {
        let (root, _store, project) = fixture();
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
            reader.project_by_path(&project.path).unwrap(),
            Some(project)
        );
        assert_eq!(reader.project_by_path(Path::new("/missing")).unwrap(), None);
    }
}

#[cfg(unix)]
#[test]
fn project_lookup_rejects_non_utf8_without_lossy_matching() {
    use std::{ffi::OsString, os::unix::ffi::OsStringExt, path::PathBuf};

    let (_root, store, _project) = fixture();
    let valid = Path::new("/workspace/\u{fffd}");
    store.open_project(valid).unwrap();
    let invalid = PathBuf::from(OsString::from_vec(b"/workspace/\xff".to_vec()));

    assert!(matches!(
        store.project_by_path(&invalid),
        Err(HubStoreError::Unavailable { .. })
    ));
}

fn fixture() -> (TempDir, SqliteHubStore, Project) {
    let root = TempDir::new().unwrap();
    let store = SqliteHubStore::open(root.path().join("hub.sqlite3")).unwrap();
    let path = root.path().join("project");
    fs::create_dir(&path).unwrap();
    let project = store.open_project(&path.canonicalize().unwrap()).unwrap();
    (root, store, project)
}
