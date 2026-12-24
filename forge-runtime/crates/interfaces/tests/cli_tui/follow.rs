use super::{Fixture, LocalResponses, Screen, final_stream, incomplete_read};
use std::fs;

#[test]
fn follow_pins_the_run_while_another_process_resumes_it() {
    let fixture = incomplete_read(true);
    let mut screen = Screen::open(fixture.cli().args(["tui", "--dev"]));
    screen.wait_for("Incomplete");
    screen.send("2f");
    screen.wait_for("METADATA ONLY");
    screen.wait_for("#1  00:00:00Z  Run started");
    screen.wait_for("Following · seq 1 · waiting for events");

    // Neither the normal confirmation sequence nor other actions can leave
    // the pinned view or write to the Project.
    screen.send("ryinegjk13\t\r");
    screen.wait_for("f/Esc Back");
    let result = fixture
        .cli()
        .args(["run", "resume", "incomplete-run"])
        .output()
        .unwrap();
    assert!(result.status.success(), "{result:?}");
    screen.wait_for("Run finished");
    screen.wait_for("Completed · seq");
    screen.wait_for("follow ended");
    screen.send("f");
    screen.wait_for("Read README.md successfully");
    screen.wait_for("Back to local Run history");
    screen.send("r");
    screen.wait_for("Select an incomplete run");
    screen.close("q");
}

#[test]
fn follow_empty_journal_is_idle_and_escape_restores_browsing() {
    let fixture = incomplete_read(false);
    // Another client holds a legitimate SQLite WAL/SHM pair. A plain
    // immutable Run query would reject it, both at entry and on Escape.
    let connection = rusqlite::Connection::open(fixture.state.path().join("hub.sqlite3")).unwrap();
    connection
        .execute_batch("BEGIN; SELECT id FROM runs;")
        .unwrap();
    assert!(fixture.state.path().join("hub.sqlite3-shm").exists());
    let mut screen = Screen::open(fixture.cli().arg("tui"));
    screen.send("2f");
    screen.wait_for("Following · seq 0 · waiting for events");
    screen.send("\x1b");
    screen.wait_for("no journal entry to resume");
    screen.wait_for("Back to local Run history");
    screen.send("n");
    screen.wait_for("New session");
    screen.send("\x03");
    screen.wait_for("Cancelled");
    screen.close("q");
}

#[test]
fn follow_unavailable_stays_pinned_until_explicit_exit() {
    let fixture = incomplete_read(true);
    let mut screen = Screen::open(fixture.cli().arg("tui"));
    screen.send("2");
    screen.wait_for("f Follow");
    let database = fixture.state.path().join("hub.sqlite3");
    let moved = fixture.state.path().join("moved.sqlite3");
    fs::rename(&database, &moved).unwrap();
    screen.send("f");
    screen.wait_for("! Follow unavailable");
    screen.send("r");
    screen.wait_for("f/Esc Back");
    assert!(!database.exists());
    fs::rename(moved, database).unwrap();
    screen.send("f");
    screen.wait_for("Follow closed · Enter to open local history");
    screen.send("\r");
    screen.wait_for("Incomplete");
    screen.send("r");
    screen.wait_for("Resume run?");
    screen.send("n");
    screen.wait_for("Cancelled");
    screen.close("q");
}

#[test]
fn follow_loses_visibility_without_reopening_the_private_journal() {
    let fixture = incomplete_read(true);
    let mut screen = Screen::open(fixture.cli().arg("tui"));
    screen.send("2f");
    screen.wait_for("Following · seq 1 · waiting for events");
    let db = rusqlite::Connection::open(fixture.state.path().join("hub.sqlite3")).unwrap();
    db.execute(
        "INSERT INTO conversation_owners
         SELECT conversation_id, 'issuer', 'subject', 'tenant', 1 FROM runs
         WHERE id = 'incomplete-run'",
        [],
    )
    .unwrap();
    screen.wait_for("! Select a local Run in this project");
    screen.send("\x1b");
    screen.wait_for("Local history closed");
    screen.wait_for("Follow closed · Enter to open local history");
    screen.send("r");
    screen.wait_for("! Select an incomplete run");
    screen.close("q");
}

#[test]
fn ctrl_c_in_follow_leaves_the_other_terminal_running() {
    let fixture = Fixture::new();
    let (server, gate) = LocalResponses::start_gated(final_stream("Owner completed"));
    let mut owner = Screen::open(&mut fixture.agent(&server));
    owner.send("iObserve this run\r");
    owner.wait_for("Asking");
    gate.wait_for_request();

    let mut observer = Screen::open(fixture.cli().arg("tui"));
    observer.send("2f");
    observer.wait_for("waiting for events");
    observer.close("\x03");

    gate.release();
    owner.wait_for("Owner completed");
    owner.wait_for("Run completed");
    owner.close("q");
    assert_eq!(server.finish().len(), 1);
}
