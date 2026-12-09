use std::path::Path;

use rusqlite::{Connection, StatementStatus, params};
use tempfile::TempDir;

use crate::{
    runtime_domain::{HubStore, Project},
    sqlite_hub::SqliteHubStore,
};

use super::project_by_path_with_observer;

#[test]
fn project_path_lookup_seeks_without_scanning_unrelated_projects() {
    let root = TempDir::new().unwrap();
    let store = SqliteHubStore::open(root.path().join("hub.sqlite3")).unwrap();
    let path = Path::new("/workspace/selected");
    let missing = Path::new("/workspace/missing");
    let project = store.open_project(path).unwrap();
    let mut connection = store.connect().unwrap();
    let (found_before, hit_steps_before) = measure_lookup(&connection, path);
    let (absent_before, miss_steps_before) = measure_lookup(&connection, missing);
    assert_eq!(found_before, Some(project));
    assert_eq!(absent_before, None);

    insert_unrelated_projects(&mut connection);
    let (found_after, hit_steps_after) = measure_lookup(&connection, path);
    let (absent_after, miss_steps_after) = measure_lookup(&connection, missing);
    assert_eq!(found_after, found_before);
    assert_eq!(absent_after, absent_before);
    assert!(hit_steps_after <= hit_steps_before + 64);
    assert!(miss_steps_after <= miss_steps_before + 64);
    eprintln!(
        "Project lookup VM steps: hit {hit_steps_before} -> {hit_steps_after}, \
         miss {miss_steps_before} -> {miss_steps_after}"
    );
}

fn measure_lookup(connection: &Connection, path: &Path) -> (Option<Project>, i32) {
    let mut vm_steps = 0;
    let project = project_by_path_with_observer(connection, path, |statement| {
        vm_steps = statement.get_status(StatementStatus::VmStep);
        assert_eq!(statement.get_status(StatementStatus::FullscanStep), 0);
    })
    .unwrap();
    assert!(vm_steps > 0);
    (project, vm_steps)
}

fn insert_unrelated_projects(connection: &mut Connection) {
    let transaction = connection.transaction().unwrap();
    for index in 0..4096 {
        transaction
            .execute(
                "INSERT INTO projects(id,name,canonical_path,created_at_ms)
                 VALUES(?1,?1,?2,0)",
                params![
                    format!("unrelated-{index:04}"),
                    format!("/workspace/other-{index:04}")
                ],
            )
            .unwrap();
    }
    transaction.commit().unwrap();
}
