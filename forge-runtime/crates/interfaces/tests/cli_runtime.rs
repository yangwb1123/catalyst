#[path = "cli_runtime/protocol.rs"]
mod protocol;
#[allow(dead_code)]
mod support;

use std::{
    collections::BTreeSet,
    fs,
    path::Path,
    process::{Command, Output},
};

use forge_runtime_domain::{ConversationOwner, ConversationScope, HubStore, OwnedRunSummary};
use serde_json::{Value, json};
use tempfile::TempDir;

use support::{
    RunFixture, assert_success, fixture, fixture_store, invoke, parse_jsonl, path_text, run_json,
    start_arguments, text_field,
};

fn command(state: &Path, project: &Path) -> Command {
    let mut cmd = Command::new(env!("CARGO_BIN_EXE_forge-runtime"));
    cmd.arg("--state-dir").arg(state).arg("-C").arg(project);
    cmd
}

fn runtime(f: &RunFixture, args: &[&str]) -> Output {
    command(f.state.path(), f.project.path())
        .arg("runtime")
        .args(args)
        .output()
        .unwrap()
}

fn assert_private(f: &RunFixture, output: &Output) {
    for bytes in [&output.stdout, &output.stderr] {
        let text = String::from_utf8_lossy(bytes);
        for secret in [
            path_text(f.project.path()),
            path_text(f.state.path()),
            "private-marker",
            "inspect the durable workspace",
            "README.md",
            "read_file",
            "assistant_delta",
            "tool_started",
            "message_committed",
        ] {
            assert!(!text.contains(secret), "unexpected {secret} in {text}");
        }
    }
}

fn rows(f: &RunFixture, output: &Output) -> Vec<Value> {
    assert_success(output);
    assert_private(f, output);
    assert!(output.stdout.ends_with(b"\n"));
    parse_jsonl(output)
}

fn success(row: &Value, method: &str) {
    assert_eq!(row["v"], 1, "{row}");
    assert_eq!(row["ok"], true, "{row}");
    assert_eq!(row["method"], method);
    assert!(row["project_id"].as_str().is_some_and(|id| !id.is_empty()));
    assert!(row["data"].is_object());
    assert!(row.get("error").is_none());
}

fn page(f: &RunFixture, args: &[&str]) -> Value {
    let mut result = rows(f, &runtime(f, args));
    assert_eq!(result.len(), 1);
    success(&result[0], args[0]);
    result.pop().unwrap()["data"].take()
}

fn rejected(output: &Output) {
    assert!(!output.status.success(), "{output:?}");
    assert_ne!(output.status.code(), Some(101), "{output:?}");
}

fn cursor(data: &Value) -> &str {
    let token = data["next_cursor"].as_str().expect("continuation token");
    assert!(!token.is_empty());
    token
}

fn completed_run(f: &RunFixture) -> Vec<Value> {
    let output = invoke(&start_arguments(f, "private-marker-run"));
    assert_success(&output);
    let events = parse_jsonl(&output);
    assert_eq!(events.last().unwrap()["outcome"]["status"], "completed");
    events
}

fn pending_restart(f: &RunFixture, source: &str) -> String {
    let row = run_json(&[
        "--state-dir",
        path_text(f.state.path()),
        "-C",
        path_text(f.project.path()),
        "--json",
        "--idempotency-key",
        "private-marker-restart",
        "run",
        "restart",
        source,
    ]);
    assert_eq!(row["journal_events"], 1);
    text_field(&row, &["run_id"])
}

struct Sessions {
    visible: BTreeSet<String>,
    hidden: [String; 3],
    other_project: TempDir,
}

fn create_sessions(f: &RunFixture) -> Sessions {
    let store = fixture_store(f);
    let scope = store
        .conversation_by_id(&f.conversation_id)
        .unwrap()
        .unwrap()
        .scope;
    let second = store
        .create_conversation(&scope, "Second", "second")
        .unwrap();
    let third = store.create_conversation(&scope, "Third", "third").unwrap();
    let owned = store
        .create_owned_conversation(
            &ConversationOwner {
                issuer: "issuer".into(),
                subject: "subject".into(),
                tenant_id: "tenant".into(),
            },
            &scope,
            "private-marker-owned",
            "owned",
        )
        .unwrap();
    let global = store
        .create_conversation(
            &ConversationScope::Global,
            "private-marker-global",
            "global",
        )
        .unwrap();
    let other = TempDir::new().unwrap();
    let foreign = store
        .open_project(&other.path().canonicalize().unwrap())
        .unwrap();
    let hidden = store
        .create_conversation(
            &ConversationScope::Project(foreign.id),
            "private-marker-foreign",
            "foreign",
        )
        .unwrap();

    Sessions {
        visible: BTreeSet::from([f.conversation_id.clone(), second.id, third.id]),
        hidden: [global.id, owned.id, hidden.id],
        other_project: other,
    }
}

#[test]
fn session_pages_are_local_to_one_project_and_exclude_owned_conversations() {
    let f = fixture();
    let sessions = create_sessions(&f);
    let database = f.state.path().join("hub.sqlite3");
    let before = fs::read(&database).unwrap();
    let first = page(&f, &["sessions", "--limit", "1"]);
    let next = page(
        &f,
        &["sessions", "--limit", "1", "--cursor", cursor(&first)],
    );
    let last = page(&f, &["sessions", "--cursor", cursor(&next), "--limit", "1"]);
    assert_eq!(first["has_more"], true);
    assert_eq!(next["has_more"], true);
    assert_eq!(last["has_more"], false);
    assert!(last["next_cursor"].is_null());
    let mut ids = BTreeSet::new();
    for data in [&first, &next, &last] {
        let [session] = data["sessions"].as_array().unwrap().as_slice() else {
            panic!("expected one session in {data}");
        };
        assert_eq!(session.as_object().unwrap().len(), 4);
        assert!(session["title"].is_string());
        assert!(session["created_at_ms"].is_u64());
        assert!(session["updated_at_ms"].is_u64());
        ids.insert(text_field(session, &["id"]));
    }
    assert_eq!(ids, sessions.visible);
    assert_eq!(page(&f, &["runs", &f.conversation_id])["runs"], json!([]));
    let absent = runtime(&f, &["runs", "missing"]);
    rejected(&absent);
    for id in sessions.hidden {
        let denied = runtime(&f, &["runs", &id]);
        rejected(&denied);
        assert_private(&f, &denied);
        assert_eq!(denied.stdout, absent.stdout);
    }
    let denied = command(f.state.path(), sessions.other_project.path())
        .args(["runtime", "sessions", "--cursor", cursor(&first)])
        .output()
        .unwrap();
    rejected(&denied);
    rejected(&runtime(
        &f,
        &["runs", &f.conversation_id, "--cursor", cursor(&first)],
    ));
    assert!(
        before == fs::read(database).unwrap(),
        "Hub contents changed"
    );
}

#[test]
fn run_pages_and_event_cursors_cannot_cross_conversations_or_runs() {
    let f = fixture();
    let id = &f.conversation_id;
    let source = text_field(&completed_run(&f)[0], &["run_id"]);
    let restart = pending_restart(&f, &source);
    let store = fixture_store(&f);
    let scope = store.conversation_by_id(id).unwrap().unwrap().scope;
    let other = store.create_conversation(&scope, "Other", "other").unwrap();

    let first = page(&f, &["runs", id, "--limit", "1"]);
    let last = page(
        &f,
        &["runs", id, "--limit", "1", "--cursor", cursor(&first)],
    );
    assert_eq!(first["has_more"], true);
    assert_eq!(last["has_more"], false);
    assert!(last["next_cursor"].is_null());
    let mut found = BTreeSet::new();
    for data in [&first, &last] {
        assert_eq!(data["conversation_id"], *id);
        let runs: Vec<OwnedRunSummary> = serde_json::from_value(data["runs"].clone()).unwrap();
        assert_eq!(runs.len(), 1);
        assert_eq!(runs[0].prompt_id, f.prompt_id);
        found.insert(runs[0].run_id.clone());
    }
    assert_eq!(found, BTreeSet::from([source.clone(), restart.clone()]));
    let events = page(&f, &["events", id, &source, "--limit", "1"]);
    rejected(&runtime(
        &f,
        &["runs", &other.id, "--cursor", cursor(&first)],
    ));
    rejected(&runtime(&f, &["events", &other.id, &source]));
    rejected(&runtime(
        &f,
        &["events", id, &restart, "--cursor", cursor(&events)],
    ));
    rejected(&runtime(
        &f,
        &["events", id, &source, "--cursor", cursor(&first)],
    ));
    let mut damaged = cursor(&events).to_owned();
    damaged.replace_range(..1, if damaged.starts_with('A') { "B" } else { "A" });
    rejected(&runtime(&f, &["events", id, &source, "--cursor", &damaged]));
}
