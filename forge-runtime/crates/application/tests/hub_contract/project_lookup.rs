use std::path::Path;

use forge_runtime_application::{HubError, HubService};
use forge_runtime_domain::{ConversationScope, HubStore};

use super::{hub_support::MemoryHubStore, service};

#[test]
fn open_project_requires_a_normalized_absolute_path() {
    let service = service();

    assert!(matches!(
        service.open_project(Path::new("relative/project")),
        Err(HubError::InvalidProjectPath)
    ));
    assert!(matches!(
        service.open_project(Path::new("/workspace/../escape")),
        Err(HubError::InvalidProjectPath)
    ));
    for path in [
        "/workspace/./frontend",
        "/workspace//frontend",
        "/workspace/frontend/",
    ] {
        assert!(matches!(
            service.open_project(Path::new(path)),
            Err(HubError::InvalidProjectPath)
        ));
    }

    let project = service
        .open_project(Path::new("/workspace/frontend"))
        .expect("absolute project opens");
    assert_eq!(project.name, "frontend");
    assert_eq!(project.path, Path::new("/workspace/frontend"));
}

#[test]
fn project_lookup_returns_only_an_existing_exact_path_without_mutation() {
    let store = MemoryHubStore::shared();
    let service = HubService::new(store.clone());
    let path = Path::new("/workspace/Frontend");
    let project = service.open_project(path).expect("register Project");
    let before = store.snapshot(&ConversationScope::Global).unwrap();

    assert_eq!(service.project_by_path(path).unwrap(), Some(project));
    for missing in [
        "/workspace/frontend",
        "/workspace/Front",
        "/workspace/Frontend/child",
        "/workspace/unregistered",
    ] {
        assert_eq!(service.project_by_path(Path::new(missing)).unwrap(), None);
    }
    let after = store.snapshot(&ConversationScope::Global).unwrap();
    assert_eq!(after.projects, before.projects);
    assert!(after.conversations.is_empty());
}

#[test]
fn project_lookup_requires_a_normalized_absolute_path() {
    let store = MemoryHubStore::shared();
    let service = HubService::new(store.clone());
    for invalid in [
        "relative/project",
        "/workspace/../escape",
        "/workspace/./frontend",
        "/workspace//frontend",
        "/workspace/frontend/",
    ] {
        assert!(matches!(
            service.project_by_path(Path::new(invalid)),
            Err(HubError::InvalidProjectPath)
        ));
    }
    assert!(
        store
            .snapshot(&ConversationScope::Global)
            .unwrap()
            .projects
            .is_empty()
    );
}

#[test]
fn project_lookup_does_not_require_an_existing_workspace() {
    let root = tempfile::TempDir::new().unwrap();
    let path = root.path().canonicalize().unwrap().join("absent");
    let service = HubService::new(MemoryHubStore::shared());
    let project = service.open_project(&path).unwrap();

    assert_eq!(service.project_by_path(&path).unwrap(), Some(project));
    assert!(!path.exists());
}
