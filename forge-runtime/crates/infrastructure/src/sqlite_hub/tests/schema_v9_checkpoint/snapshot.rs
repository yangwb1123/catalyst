use std::collections::BTreeMap;

use rusqlite::{Connection, types::ValueRef};

#[derive(Debug, Eq, PartialEq)]
pub(super) struct Snapshot {
    pub(super) catalog: Vec<CatalogEntry>,
    pub(super) tables: BTreeMap<String, TableSnapshot>,
}

#[derive(Debug, Eq, PartialEq)]
pub(super) struct CatalogEntry {
    pub(super) object_type: String,
    pub(super) name: String,
    pub(super) table_name: String,
    pub(super) sql: Option<String>,
}

#[derive(Debug, Eq, PartialEq)]
pub(super) struct TableSnapshot {
    pub(super) columns: Vec<String>,
    pub(super) rows: Vec<Vec<Cell>>,
}

#[derive(Debug, Eq, Ord, PartialEq, PartialOrd)]
pub(super) enum Cell {
    Null,
    Integer(i64),
    RealBits(u64),
    Text(Vec<u8>),
    Blob(Vec<u8>),
}

pub(super) fn capture(connection: &Connection) -> Snapshot {
    let catalog = capture_catalog(connection);
    let tables = catalog
        .iter()
        .filter(|entry| entry.object_type == "table" && tracked_table(&entry.name))
        .map(|entry| (entry.name.clone(), capture_table(connection, &entry.name)))
        .collect();
    Snapshot { catalog, tables }
}

fn tracked_table(name: &str) -> bool {
    !name.starts_with("sqlite_") || name == "sqlite_sequence"
}

fn capture_catalog(connection: &Connection) -> Vec<CatalogEntry> {
    let mut statement = connection
        .prepare(
            "SELECT type, name, tbl_name, sql FROM main.sqlite_schema
             ORDER BY type, name, tbl_name, sql",
        )
        .expect("prepare logical fixture catalog");
    statement
        .query_map([], |row| {
            Ok(CatalogEntry {
                object_type: row.get(0)?,
                name: row.get(1)?,
                table_name: row.get(2)?,
                sql: row.get(3)?,
            })
        })
        .expect("query logical fixture catalog")
        .collect::<rusqlite::Result<_>>()
        .expect("read logical fixture catalog")
}

fn capture_table(connection: &Connection, name: &str) -> TableSnapshot {
    let identifier = name.replace('"', "\"\"");
    let mut statement = connection
        .prepare(&format!("SELECT * FROM main.\"{identifier}\""))
        .expect("prepare complete fixture table");
    let columns: Vec<String> = statement
        .column_names()
        .into_iter()
        .map(str::to_owned)
        .collect();
    let mut rows = statement
        .query_map([], |row| {
            (0..columns.len())
                .map(|index| row.get_ref(index).map(capture_cell))
                .collect::<rusqlite::Result<Vec<_>>>()
        })
        .expect("query complete fixture table")
        .collect::<rusqlite::Result<Vec<_>>>()
        .expect("read complete fixture table");
    // Keep duplicates and storage classes while ignoring physical row order.
    rows.sort_unstable();
    TableSnapshot { columns, rows }
}

fn capture_cell(value: ValueRef<'_>) -> Cell {
    match value {
        ValueRef::Null => Cell::Null,
        ValueRef::Integer(value) => Cell::Integer(value),
        ValueRef::Real(value) => Cell::RealBits(value.to_bits()),
        ValueRef::Text(value) => Cell::Text(value.to_vec()),
        ValueRef::Blob(value) => Cell::Blob(value.to_vec()),
    }
}

pub(super) fn assert_database_checks(connection: &Connection) {
    let mut integrity = connection
        .prepare("PRAGMA main.integrity_check")
        .expect("prepare fixture integrity check");
    let messages = integrity
        .query_map([], |row| row.get::<_, String>(0))
        .expect("query fixture integrity check")
        .collect::<rusqlite::Result<Vec<_>>>()
        .expect("read fixture integrity results");
    assert_eq!(messages, ["ok"], "fixture integrity check");

    let mut foreign_keys = connection
        .prepare("PRAGMA main.foreign_key_check")
        .expect("prepare fixture foreign-key check");
    let mut violations = foreign_keys
        .query([])
        .expect("query fixture foreign-key check");
    assert!(
        violations
            .next()
            .expect("read fixture foreign-key results")
            .is_none(),
        "fixture has a foreign-key violation"
    );
}

#[test]
fn snapshot_preserves_types_columns_and_duplicate_rows() {
    let connection = Connection::open_in_memory().expect("typed snapshot fixture");
    connection
        .execute_batch(
            "CREATE TABLE \"snapshot\"\"values\"(sample, payload);
             INSERT INTO \"snapshot\"\"values\" VALUES
               (-1, x'ff00'), (NULL, CAST(x'ff00' AS TEXT)),
               (-1, x'ff00'), (1.25, 'plain');",
        )
        .expect("insert typed snapshot rows");
    let state = capture(&connection);
    let table = &state.tables["snapshot\"values"];
    assert_eq!(table.columns, ["sample", "payload"]);
    assert_eq!(
        table.rows,
        [
            vec![Cell::Null, Cell::Text(vec![255, 0])],
            vec![Cell::Integer(-1), Cell::Blob(vec![255, 0])],
            vec![Cell::Integer(-1), Cell::Blob(vec![255, 0])],
            vec![
                Cell::RealBits(1.25_f64.to_bits()),
                Cell::Text(b"plain".to_vec())
            ],
        ]
    );
    assert_database_checks(&connection);
}

#[test]
fn snapshot_preserves_sequence_after_rows_are_removed() {
    let connection = Connection::open_in_memory().expect("sequence snapshot fixture");
    connection
        .execute_batch(
            "CREATE TABLE tracked(id INTEGER PRIMARY KEY AUTOINCREMENT);
             INSERT INTO tracked DEFAULT VALUES;
             DELETE FROM tracked;",
        )
        .expect("advance fixture sequence");
    let state = capture(&connection);
    assert!(state.tables["tracked"].rows.is_empty());
    let sequence = &state.tables["sqlite_sequence"];
    assert_eq!(sequence.columns, ["name", "seq"]);
    assert_eq!(
        sequence.rows,
        [vec![Cell::Text(b"tracked".to_vec()), Cell::Integer(1)]]
    );
}
