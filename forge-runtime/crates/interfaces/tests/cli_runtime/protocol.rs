use std::{
    io::{Read, Write},
    process::{Output, Stdio},
    thread,
    time::{Duration, Instant},
};

use serde_json::{Value, json};
use tempfile::TempDir;

use super::{
    RunFixture, assert_private, assert_success, command, completed_run, cursor, fixture, invoke,
    page, parse_jsonl, path_text, pending_restart, rejected, rows, runtime, success, text_field,
};

fn serve(f: &RunFixture, input: &[u8]) -> Vec<Value> {
    let mut child = command(f.state.path(), f.project.path())
        .args(["runtime", "serve"])
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .unwrap();
    child.stdin.take().unwrap().write_all(input).unwrap();
    rows(f, &child.wait_with_output().unwrap())
}

fn error(row: &Value) {
    assert_eq!(row["v"], 1, "{row}");
    assert_eq!(row["ok"], false, "{row}");
    assert!(row.get("id").is_some());
    assert!(row["error"].as_str().is_some_and(|code| !code.is_empty()));
    assert_eq!(row.as_object().unwrap().len(), 4);
}

#[test]
fn serve_recovers_at_the_next_line_after_oversize_binary_and_malformed_requests() {
    let f = fixture();
    let valid = br#"{"v":1,"id":"good.1-_","method":"sessions","limit":32}"#;
    // The oversized frame would be a valid request if parsed or truncated.
    let mut input = valid.to_vec();
    input.resize(16 * 1024 + 1, b' ');
    input.extend_from_slice(b"\n\xff\nprivate-marker\n");
    input.extend_from_slice(valid);
    input.resize(input.len() + (16 * 1024 - 1 - valid.len()), b' ');
    input.push(b'\n');
    input.extend_from_slice(valid); // A partial frame at EOF cannot be committed.
    let replies = serve(&f, &input);
    assert_eq!(replies.len(), 5);
    replies[..3].iter().for_each(error);
    success(&replies[3], "sessions");
    assert_eq!(replies[3]["id"], "good.1-_");
    assert_eq!(replies[3]["data"]["sessions"][0]["id"], f.conversation_id);
    error(&replies[4]);
}

#[test]
fn serve_rejects_out_of_scope_fields_and_preserves_request_boundaries() {
    let f = fixture();
    let invalid = [
        json!({"v":1,"id":"object","method":{"sessions":null}}),
        json!({"v":2,"id":"v","method":"sessions"}),
        json!({"v":1,"id":"a","method":"sessions","limit":null}),
        json!({"v":1,"id":"b","method":"sessions","conversation_id":f.conversation_id}),
        json!({"v":1,"id":"c","method":"sessions","cursor":""}),
        json!({"v":1,"id":"d","method":"runs","conversation_id":f.conversation_id,"wait_ms":0}),
        json!({"v":1,"id":"e","method":"runs","conversation_id":f.conversation_id,"run_id":"x"}),
        json!({"v":1,"id":"f","method":"events","conversation_id":f.conversation_id}),
        json!({"v":1,"id":"g","method":"sessions","project_id":"private-marker"}),
        json!({"v":1,"id":"h","method":"private-marker"}),
        json!({"v":1,"id":"private-marker!","method":"sessions"}),
        json!({"v":1,"id":"x".repeat(65),"method":"sessions"}),
        json!({"v":1,"id":"i","method":"sessions","limit":33}),
        json!({"v":1,"id":"j","method":"sessions","limit":"1"}),
        json!({"v":1,"id":"k","method":"sessions","limit":0}),
    ];
    let mut input = Vec::new();
    for request in &invalid {
        writeln!(input, "{request}").unwrap();
    }
    input.extend_from_slice(b"{\"v\":1,\"id\":\"one\",\"id\":\"two\",\"method\":\"sessions\"}\n");
    let runs = json!({"v":1,"id":"list","method":"runs","conversation_id":f.conversation_id});
    writeln!(input, "{runs}").unwrap();
    let replies = serve(&f, &input);
    assert_eq!(replies.len(), invalid.len() + 2);
    replies[..=invalid.len()].iter().for_each(error);
    let last = replies.last().unwrap();
    success(last, "runs");
    assert_eq!(last["id"], "list");
    assert_eq!(last["data"], page(&f, &["runs", &f.conversation_id]));
}

fn poll_pending_run(f: &RunFixture, run: &str) -> String {
    let id = &f.conversation_id;
    let initial = page(f, &["events", id, run]);
    assert_eq!(initial["status"], "nonterminal");
    assert_eq!(initial["events"][0]["type"], "run_started");
    assert_eq!(initial["scanned_through_sequence"], 1);
    let request = json!({
        "v":1, "id":"poll", "method":"events", "conversation_id":id, "run_id":run,
        "cursor":cursor(&initial), "wait_ms":2,
    });
    let mut forbidden = request.clone();
    forbidden["follow"] = json!(false);
    let mut excessive = request.clone();
    excessive["wait_ms"] = json!(5001);
    let replies = serve(
        f,
        format!("{forbidden}\n{excessive}\n{request}\n").as_bytes(),
    );
    assert_eq!(replies.len(), 3);
    error(&replies[0]);
    error(&replies[1]);
    success(&replies[2], "events");
    assert_eq!(replies[2]["id"], "poll");
    let timeout = &replies[2]["data"];
    assert_eq!(timeout["timed_out"], true);
    assert_eq!(timeout["events"], json!([]));
    assert_eq!(timeout["scanned_through_sequence"], 1);
    assert_eq!(timeout["has_more"], false);
    cursor(timeout).to_owned()
}

#[test]
fn a_timed_out_serve_cursor_resumes_from_the_next_committed_event_in_a_fresh_cli() {
    let f = fixture();
    let source = text_field(&completed_run(&f)[0], &["run_id"]);
    let run = pending_restart(&f, &source);
    let id = &f.conversation_id;
    let token = poll_pending_run(&f, &run);
    let resumed = command(f.state.path(), f.project.path())
        .args(["run", "resume", &run])
        .output()
        .unwrap();
    assert_success(&resumed);
    let events = parse_jsonl(&resumed);
    let tail = page(
        &f,
        &["events", id, &run, "--cursor", &token, "--limit", "32"],
    );
    assert_eq!(tail["after_sequence"], 1);
    assert_eq!(tail["events"][0]["seq"], 2);
    assert_eq!(tail["events"].as_array().unwrap().len(), events.len());
    assert_eq!(tail["latest_sequence"], events.last().unwrap()["seq"]);
    assert_eq!(tail["status"], "completed");
    assert_eq!(tail["timed_out"], false);
    assert_eq!(tail["has_more"], false);
    let end = page(
        &f,
        &[
            "events",
            id,
            &run,
            "--cursor",
            cursor(&tail),
            "--wait-ms",
            "1",
        ],
    );
    assert_eq!(end["events"], json!([]));
    assert_eq!(end["timed_out"], false);
    assert_eq!(cursor(&end), cursor(&tail));
}

// Bound a regression where follow keeps polling a completed Run forever.
fn follow(f: &RunFixture, run: &str, token: &str) -> Output {
    let mut child = command(f.state.path(), f.project.path())
        .args([
            "--json",
            "runtime",
            "events",
            &f.conversation_id,
            run,
            "--limit",
            "2",
            "--cursor",
            token,
            "--follow",
        ])
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .unwrap();
    let mut stdout = child.stdout.take().unwrap();
    let reader = thread::spawn(move || {
        let mut bytes = Vec::new();
        stdout.read_to_end(&mut bytes).unwrap();
        bytes
    });
    let deadline = Instant::now() + Duration::from_secs(10);
    while child.try_wait().unwrap().is_none() {
        if Instant::now() > deadline {
            let _ = child.kill();
            let _ = child.wait();
            panic!("follow did not stop at the terminal event");
        }
        thread::sleep(Duration::from_millis(10));
    }
    let mut output = child.wait_with_output().unwrap();
    output.stdout = reader.join().unwrap();
    output
}

#[test]
fn follow_drains_all_remaining_pages_even_if_the_initial_status_is_terminal() {
    let f = fixture();
    let source = completed_run(&f);
    let run = text_field(&source[0], &["run_id"]);
    let first = page(&f, &["events", &f.conversation_id, &run, "--limit", "1"]);
    assert_eq!(first["status"], "completed");
    assert_eq!(first["has_more"], true);
    let rest = rows(&f, &follow(&f, &run, cursor(&first)));
    let mut markers = first["events"].as_array().unwrap().clone();
    for (index, row) in rest.iter().enumerate() {
        success(row, "events");
        let data = &row["data"];
        assert_eq!(data["conversation_id"], f.conversation_id);
        assert_eq!(data["run_id"], run);
        assert_eq!(data["after_sequence"], markers.len());
        assert_eq!(data["latest_sequence"], source.len());
        assert_eq!(data["has_more"], index + 1 < rest.len());
        let events = data["events"].as_array().unwrap();
        assert!((1..=2).contains(&events.len()));
        markers.extend_from_slice(events);
        assert_eq!(data["scanned_through_sequence"], markers.len());
        cursor(data);
    }
    assert_eq!(markers.len(), source.len());
    for (marker, raw) in markers.iter().zip(&source) {
        let kind = match raw["type"].as_str().unwrap() {
            basic @ ("run_started" | "turn_started" | "run_finished") => basic,
            _ => "activity",
        };
        assert_eq!(
            marker,
            &json!({
                "seq":raw["seq"], "emitted_at_ms":raw["emitted_at_ms"], "type":kind,
            })
        );
    }
}

#[test]
fn malformed_cli_options_are_rejected_before_storage() {
    let f = fixture();
    for args in [
        "sessions --limit 0",
        "sessions --limit 33",
        "sessions --limit 2 --limit 2",
        "sessions --follow",
        "runs",
        "runs session --wait-ms 0",
        "events session",
        "events session run --wait-ms 5001",
        "events session run --wait-ms 0 --follow",
        "serve --limit 2",
    ] {
        let output = runtime(&f, &args.split_ascii_whitespace().collect::<Vec<_>>());
        assert_eq!(output.status.code(), Some(2), "{args}: {output:?}");
        assert!(output.stdout.is_empty());
        assert!(!output.stderr.is_empty());
    }
    let missing = f.state.path().join("unopened");
    let bare = invoke(&["--state-dir", path_text(&missing), "runtime"]);
    assert_eq!(bare.status.code(), Some(2));
    assert!(!missing.exists());
    let no_project = invoke(&[
        "--state-dir",
        path_text(f.state.path()),
        "runtime",
        "sessions",
    ]);
    assert_eq!(no_project.status.code(), Some(2));
}

#[test]
fn runtime_does_not_create_state_register_a_project_or_upgrade_a_hub() {
    let f = fixture();
    let missing = f.state.path().join("missing");
    let other = TempDir::new().unwrap();
    let database = f.state.path().join("hub.sqlite3");
    let original = std::fs::read(&database).unwrap();
    for (state, project) in [
        (missing.as_path(), f.project.path()),
        (f.state.path(), other.path()),
    ] {
        let output = command(state, project)
            .args(["runtime", "sessions"])
            .output()
            .unwrap();
        rejected(&output);
        assert_private(&f, &output);
        let errors = parse_jsonl(&output);
        assert_eq!(errors.len(), 1);
        error(&errors[0]);
    }
    assert!(!missing.exists());
    assert!(original == std::fs::read(&database).unwrap());
    rusqlite::Connection::open(&database)
        .unwrap()
        .pragma_update(None, "user_version", 1)
        .unwrap();
    let old = std::fs::read(&database).unwrap();
    let output = runtime(&f, &["sessions"]);
    rejected(&output);
    assert_private(&f, &output);
    assert!(old == std::fs::read(&database).unwrap());
}
