//! Exercise project-wide task discovery and scoped, explicit actions from
//! independent clients, including an active worker behind a loopback gate.
#![cfg(unix)]

#[allow(dead_code)]
#[path = "cli_runtime_control/client.rs"]
mod client;
#[allow(dead_code)]
#[path = "cli_agent_e2e_support/mod.rs"]
mod responses;
#[path = "cli_runtime_tasks/seed.rs"]
mod seed;

use client::{Fixture, scoped, submit};
use responses::{LocalResponses, final_stream};
use seed::observed;
use serde_json::{Value, json};
use std::{fs, process::Output};

fn invoke(f: &Fixture, args: &[&str]) -> Output {
    f.command(&f.project)
        .arg("runtime")
        .args(args)
        .output()
        .unwrap()
}

fn cli(f: &Fixture, args: &[&str]) -> Value {
    let output = invoke(f, args);
    assert!(output.status.success(), "{output:?}");
    assert!(output.stderr.is_empty(), "{output:?}");
    let body = String::from_utf8(output.stdout).unwrap();
    assert_eq!(body.lines().count(), 1);
    assert!(body.ends_with('\n'));
    assert!(!body.contains("control-private"));
    if args[0] == "tasks" {
        for private in [
            "answer-marker",
            "127.0.0.1",
            "README.md",
            "read_file",
            "runtime-run-",
            "runtime-prompt-",
        ] {
            assert!(!body.contains(private), "{body}");
        }
    }
    let reply: Value = serde_json::from_str(&body).unwrap();
    assert_eq!(reply["v"], 1);
    assert_eq!(reply["method"], args[0]);
    assert_eq!(reply["ok"], true, "{reply}");
    assert!(reply["project_id"].is_string());
    reply["data"].clone()
}

fn refuse(f: &Fixture, args: &[&str]) {
    let output = invoke(f, args);
    assert!(!output.status.success(), "{output:?}");
    assert_ne!(output.status.code(), Some(101));
    for bytes in [output.stdout, output.stderr] {
        let text = String::from_utf8(bytes).unwrap();
        assert!(
            !text.contains("answer-marker") && !text.contains("control-private"),
            "{text}"
        );
    }
}

fn request() -> Value {
    json!({"v":1,"id":"summary","method":"tasks"})
}

fn complete(f: &Fixture) -> (String, String) {
    let mut client = f.control();
    let session = client.session();
    let run = client.start(&submit(&session), false);
    client.terminal(&session, &run, "completed");
    client.close();
    f.wait_for_idle();
    (session, run)
}

#[test]
fn one_page_combines_control_and_ordinary_runs_without_private_payloads() {
    let f = Fixture::new();
    let ordinary = observed(&f, "plain", "Previous request", 1);
    let (session, run) = complete(&f);
    let page = cli(&f, &["tasks"]);
    let mut reader = f.observer();
    assert_eq!(reader.data(&request()), page);
    let mut control = f.control();
    assert_eq!(control.data(&request()), page);
    let rows = page["tasks"].as_array().unwrap();
    assert_eq!(rows.len(), 2);
    assert_eq!(page["scanned"], 2);
    assert_eq!(page["has_more"], false);
    assert_eq!(page.get("next_cursor"), Some(&Value::Null));
    for (row, s, id, label, managed) in [
        (&rows[0], &session, run.as_str(), "Runtime control", true),
        (&rows[1], &ordinary, "plain", "Previous request", false),
    ] {
        let query = json!({"v":1,"id":"legacy","method":"runs","conversation_id":s});
        let mut expected = reader.data(&query)["runs"][0].clone();
        expected["title"] = json!(label);
        expected["conversation_id"] = json!(s);
        expected["control"] = json!(managed);
        assert_eq!(*row, expected);
        assert_eq!(row["run_id"], id);
    }
    assert_eq!(rows[1]["latest_sequence"], 0);
    reader.reject(&scoped("result", &session, &run));
    reader.reject(&scoped("cancel", &session, &run));
    reader.close();
    control.close();
    assert!(
        cli(&f, &["result", &session, &run])["answer"]
            .as_str()
            .unwrap()
            .contains("answer-marker")
    );
    refuse(&f, &["result", &ordinary, "plain"]);
    refuse(&f, &["cancel", &ordinary, "plain", "--confirm"]);
    refuse(&f, &["cancel", &session, &run, "--confirm"]);
}

#[test]
fn an_empty_filtered_page_still_advances_and_cursors_bind_the_query() {
    let f = Fixture::new();
    let older = observed(&f, "older", "Earlier", 1);
    let (recent, _) = complete(&f);
    let first = cli(&f, &["tasks", "--status", "nonterminal", "--limit", "1"]);
    assert_eq!(first["tasks"], json!([]));
    assert_eq!(first["scanned"], 1);
    assert_eq!(first["has_more"], true);
    let cursor = first["next_cursor"].as_str().unwrap();
    let mut reader = f.observer();
    let mut next = request();
    next["cursor"] = json!(cursor);
    reader.reject(&next);
    next["status"] = json!("completed");
    reader.reject(&next);
    next["status"] = json!("nonterminal");
    let last = reader.data(&next);
    assert_eq!(last["tasks"].as_array().unwrap().len(), 1);
    assert_eq!(last["tasks"][0]["conversation_id"], older);
    assert_eq!(last["tasks"][0]["status"], "nonterminal");
    assert_eq!(last["has_more"], false);
    assert_eq!(last["scanned"], 1);
    assert!(last["next_cursor"].is_null());
    assert_eq!(
        last,
        cli(
            &f,
            &["tasks", "--cursor", cursor, "--status", "nonterminal"]
        )
    );
    let unfiltered = cli(&f, &["tasks", "--limit", "1"]);
    let token = unfiltered["next_cursor"].as_str().unwrap();
    assert_ne!(token, cursor);
    refuse(&f, &["sessions", "--cursor", token]);
    refuse(&f, &["runs", &recent, "--cursor", token]);
    f.attach_owner(&recent);
    reader.reject(&next);
    reader.close();
}

#[test]
fn a_reader_refresh_rechecks_visibility_and_keeps_older_pages_stable() {
    let f = Fixture::new();
    observed(&f, "a", "First", 123);
    observed(&f, "b", "Second", 123);
    let mut client = f.observer();
    let mut page = request();
    page["limit"] = json!(1);
    let first = client.data(&page);
    assert_eq!(first["tasks"][0]["run_id"], "b");
    let (session, run) = complete(&f);
    assert_eq!(client.data(&page)["tasks"][0]["run_id"], run);
    page["cursor"] = first["next_cursor"].clone();
    let next = client.data(&page);
    assert_eq!(next["tasks"][0]["run_id"], "a");
    assert_eq!(next["has_more"], false);
    f.attach_owner(&session);
    let visible = client.data(&request());
    assert_eq!(visible["scanned"], 2);
    assert!(!visible.to_string().contains(&session));
    client.close();
    refuse(&f, &["result", &session, &run]);
}

#[test]
fn task_queries_are_strict_and_recover_on_the_next_frame() {
    let f = Fixture::new();
    observed(&f, "test", "Test", 1);
    let mut client = f.observer();
    for (field, value) in [
        ("conversation_id", json!("one")),
        ("run_id", json!("one")),
        ("wait_ms", json!(0)),
        ("method", json!({"tasks":null})),
        ("status", json!({"completed":null})),
        ("status", json!(null)),
        ("status", json!("running")),
        ("status", json!("Completed")),
        ("status", json!(["completed"])),
        ("status", json!("")),
        ("control", json!(true)),
        ("limit", json!(0)),
        ("limit", json!(33)),
        ("limit", json!("1")),
    ] {
        let mut invalid = request();
        invalid[field] = value;
        client.reject(&invalid);
    }
    client.send(b"{\"v\":1,\"id\":\"dup\",\"method\":\"tasks\",\"status\":\"failed\",\"status\":\"completed\"}\n");
    client.failure();
    client.reject(&json!({"v":1,"id":"other","method":"sessions","status":"completed"}));
    for status in ["completed", "cancelled", "failed", "limit_exceeded"] {
        let mut filtered = request();
        filtered["status"] = json!(status);
        let empty = client.data(&filtered);
        assert_eq!(empty["tasks"], json!([]));
        assert_eq!(empty["scanned"], 1);
    }
    assert_eq!(client.data(&request())["tasks"][0]["run_id"], "test");
    client.close();
}

#[test]
fn bad_flags_and_absent_hubs_do_not_create_state() {
    let f = Fixture::new();
    for tokens in [
        "tasks --limit 0",
        "tasks --status completed --status failed",
        "tasks --status ALL",
        "tasks session",
        "tasks --follow",
        "tasks --wait-ms 1",
        "tasks --confirm",
        "sessions --status completed",
        "runs session --status completed",
        "result session",
        "result session run --confirm",
        "cancel session run",
        "cancel session run --confirm --confirm",
    ] {
        let args = tokens.split_ascii_whitespace().collect::<Vec<_>>();
        let output = invoke(&f, &args);
        assert_eq!(output.status.code(), Some(2), "{tokens}");
        assert!(output.stdout.is_empty());
    }
    refuse(&f, &["tasks"]);
    refuse(&f, &["result", "session", "run"]);
    refuse(&f, &["cancel", "session", "run", "--confirm"]);
    assert!(!f.state.join("hub.sqlite3").exists());
}

#[test]
fn a_cold_page_never_opens_a_writer_or_claims_the_execution_lock() {
    let f = Fixture::new();
    observed(&f, "ordinary", "Cold", 1);
    let files = || {
        let mut names: Vec<_> = fs::read_dir(&f.state)
            .unwrap()
            .map(|entry| entry.unwrap().file_name())
            .collect();
        names.sort();
        names
    };
    let before = files();
    assert_eq!(cli(&f, &["tasks"])["scanned"], 1);
    let mut reader = f.observer();
    assert_eq!(reader.data(&request())["scanned"], 1);
    reader.close();
    assert_eq!(files(), before);
}

#[test]
fn a_cli_can_cancel_only_the_selected_inflight_control_run_with_confirmation() {
    let f = Fixture::new();
    let other = observed(&f, "plain", "Other", 1);
    let (server, gate) = LocalResponses::start_gated(final_stream("control-private-unsent"));
    let mut submitter = f.model(server.endpoint());
    let session = submitter.session();
    let mut job = submit(&session);
    job.as_object_mut().unwrap().remove("read_path");
    let run = submitter.start(&job, false);
    gate.wait_for_request();
    submitter.close();
    let first = cli(&f, &["tasks", "--status", "nonterminal"]);
    assert_eq!(first["scanned"], 2);
    assert_eq!(first["tasks"][0]["run_id"], run);
    assert_eq!(first["tasks"][0]["control"], true);
    refuse(&f, &["cancel", &session, &run]);
    refuse(&f, &["cancel", &other, &run, "--confirm"]);
    refuse(&f, &["result", &other, &run]);
    let pending = cli(&f, &["result", &session, &run]);
    assert_eq!(pending["status"], "nonterminal");
    assert!(pending.get("answer").is_none());
    let receipt = cli(&f, &["cancel", &session, &run, "--confirm"]);
    assert_eq!(receipt["cancel_requested"], true);
    assert_eq!(receipt["run_id"], run);
    let mut client = f.control();
    client.terminal(&session, &run, "cancelled");
    client.close();
    drop(gate);
    assert_eq!(server.finish().len(), 1);
    let final_page = cli(&f, &["tasks", "--status", "cancelled"]);
    assert_eq!(final_page["tasks"].as_array().unwrap().len(), 1);
    assert_eq!(final_page["tasks"][0]["run_id"], run);
    assert_eq!(cli(&f, &["result", &session, &run])["status"], "cancelled");
}
