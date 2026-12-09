use std::path::Path;

use rusqlite::Connection;

use crate::sqlite_hub::schema::checkpoint_test_support as checkpoint;

use super::{restrict_fixture_root, schema_v9_migration_tests::legacy_v8_database, schema_version};

#[path = "schema_v9_checkpoint/snapshot.rs"]
mod snapshot;
#[path = "schema_v9_checkpoint/upgrade.rs"]
mod upgrade;

use snapshot::{Snapshot, assert_database_checks, capture};

#[test]
fn v8_checkpoint_restores_the_pre_v9_database_without_later_writes() {
    let (_fixture_root, database) = legacy_v8_database();
    let mut live = Connection::open(&database).expect("open isolated v8 fixture");
    assert_eq!(schema_version(&live), 8);
    assert_database_checks(&live);
    let baseline = capture(&live);
    assert!(baseline.tables.values().any(|table| !table.rows.is_empty()));

    // The synthetic fixture is quiescent through creation of this checkpoint.
    let checkpoint = checkpoint::create(&live, &database);
    assert_pre_upgrade_snapshot(&checkpoint, &baseline);
    upgrade::apply(&mut live);
    assert_upgrade_preserves_baseline(&live, &baseline);
    upgrade::insert_markers(&live);
    drop(live);

    let restore_root = tempfile::tempdir().expect("create isolated restore root");
    restrict_fixture_root(&restore_root);
    let restored = restore_root.path().join("restored.sqlite3");
    checkpoint::restore(&checkpoint, &restored);
    assert_pre_upgrade_snapshot(&restored, &baseline);

    // Restore was a separate branch, not a downgrade of the upgraded file.
    let upgraded = checkpoint::open_read_only(&database);
    assert_eq!(schema_version(&upgraded), 9);
    assert_database_checks(&upgraded);
    upgrade::assert_markers(&upgraded);
}

fn assert_pre_upgrade_snapshot(path: &Path, baseline: &Snapshot) {
    let connection = checkpoint::open_read_only(path);
    assert_eq!(schema_version(&connection), 8);
    assert_database_checks(&connection);
    let observed = capture(&connection);
    assert!(!observed.tables.contains_key("group_agent_graph_runs"));
    assert!(!observed.tables.contains_key("group_agent_graph_run_events"));
    assert_eq!(&observed, baseline, "pre-upgrade logical snapshot changed");
    upgrade::assert_legacy_marker_absent(&connection);
}

fn assert_upgrade_preserves_baseline(connection: &Connection, baseline: &Snapshot) {
    assert_eq!(schema_version(connection), 9);
    assert_database_checks(connection);
    let upgraded = capture(connection);
    assert!(upgraded.tables.contains_key("group_agent_graph_runs"));
    assert!(upgraded.tables.contains_key("group_agent_graph_run_events"));
    for object in &baseline.catalog {
        assert!(
            upgraded.catalog.contains(object),
            "changed object: {object:?}"
        );
    }
    for (name, table) in &baseline.tables {
        assert_eq!(
            upgraded.tables.get(name),
            Some(table),
            "changed table {name}"
        );
    }
}
