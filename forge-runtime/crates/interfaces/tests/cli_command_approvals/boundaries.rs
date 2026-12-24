use super::{
    ARGS, Fixture, LocalResponses, SCRIPT, assert_model_saw, assert_no_execution, final_stream,
    invocation, json, refused, tool_stream,
};
use crate::fixture::Request;
use forge_runtime_infrastructure::SqliteHubStore;
use std::{fs, os::unix::fs::PermissionsExt};
use tempfile::NamedTempFile;

#[test]
fn bad_option_combinations_fail_before_creating_agent_state() {
    let f = Fixture::new();
    let cases: &[&[&str]] = &[
        &["--approve-commands"],
        &["--dev", "--approve-commands", "--approve-commands"],
        &["--dev", "--accept", "--approve-commands"],
        &["--dev", "already-a-prompt", "--approve-commands"],
        &["--dev", "--approval-timeout-ms", "2000"],
        &["--dev", "--approve-commands", "--approval-timeout-ms", "0"],
        &[
            "--dev",
            "--approve-commands",
            "--approval-timeout-ms",
            "3600001",
        ],
        &[
            "--dev",
            "--approve-commands",
            "--approval-timeout-ms",
            "500",
            "--approval-timeout-ms",
            "501",
        ],
    ];
    for options in cases {
        let output = f.agent("http://127.0.0.1:9/v1", options).output().unwrap();
        refused(&output);
        assert!(!f.state.exists(), "{options:?} created state");
    }
}

#[test]
fn invalid_approval_identifiers_and_hashes_fail_before_creating_state() {
    let f = Fixture::new();
    assert!(f.list(true).is_empty());
    assert!(!f.state.exists());
    for args in [
        &["approvals", "command", "cmd-too-short"][..],
        &[
            "approvals",
            "command",
            "cp-00000000000000000000000000000000",
        ],
        &["approvals", "commands", "--all", "--all"],
        &[
            "approvals",
            "approve",
            "cmd-00000000000000000000000000000000",
            "--confirm",
            "bad",
        ],
    ] {
        refused(&f.invoke(args));
        assert!(!f.state.exists(), "{args:?} created state");
    }
}

#[test]
fn guarded_agent_refuses_state_inside_the_editable_project_before_creating_it() {
    let mut f = Fixture::new();
    f.state = f.project.join("state");
    refused(&f.agent("http://127.0.0.1:9/v1", ARGS).output().unwrap());
    assert!(!f.state.exists());
}

#[test]
fn a_changed_record_cannot_be_reviewed_or_approved_and_stops_the_waiter() {
    let f = Fixture::new();
    let server = super::server();
    let mut agent = f.spawn(&server, ARGS);
    let req = f.pending(&mut agent);
    let home = f.state.join("command-approvals-v1");
    let folder = fs::read_dir(&home).unwrap().next().unwrap().unwrap().path();
    let record = folder.join(&req.id).join("record.json");
    assert_eq!(
        fs::metadata(&record).unwrap().permissions().mode() & 0o077,
        0
    );
    let mut changed: serde_json::Value =
        serde_json::from_slice(&fs::read(&record).unwrap()).unwrap();
    changed["request"]["argv"][1] = json!("printf changed >> marker.txt");
    let replacement = NamedTempFile::new_in(&folder).unwrap();
    serde_json::to_writer(replacement.as_file(), &changed).unwrap();
    replacement.persist(&record).unwrap();

    refused(&f.invoke(&["approvals", "command", &req.id]));
    refused(&f.invoke(&req.args("approve")));
    assert_no_execution(&agent.finish(0));
    assert_model_saw(&server.finish()[1], "call-1", "invalid_command_record");
    assert!(!f.marker().exists());
}

#[test]
fn a_run_resumed_before_the_first_tool_keeps_its_command_approval_requirement() {
    let f = Fixture::new();
    let server = super::server();
    // Deterministically interrupt the initial launch after the run is durable,
    // before it can send a provider request or execute a tool.
    fs::create_dir(&f.state).unwrap();
    let store = SqliteHubStore::open(f.state.join("hub.sqlite3")).unwrap();
    let guard = store.try_acquire_run_execution_guard().unwrap();
    let events = f.spawn(&server, ARGS).finish(1);
    drop(guard);
    assert_eq!(events[0]["type"], "agent_started");
    assert_eq!(events[0]["command_approval_required"], true);
    let run = events[0]["run_id"].as_str().unwrap();
    assert!(f.list(true).is_empty());
    let mut agent = f.resume(&server, run);
    let req = f.pending(&mut agent);
    assert_eq!(req.run, run);
    super::assert_review(&f, &req);
    f.decide(&req, "reject");
    assert_no_execution(&agent.finish(0));
    assert_model_saw(&server.finish()[1], "call-1", "command_rejected:");
    assert!(!f.marker().exists());
}

#[test]
fn invalid_command_arguments_do_not_create_an_approvable_request() {
    let f = Fixture::new();
    let invalid = tool_stream(
        1,
        "exec_command",
        &json!({
            "program":"/bin/sh","argv":["-c",SCRIPT],"timeout_ms":0
        }),
    );
    let server = LocalResponses::start(vec![invalid, final_stream("recovered")]);
    let events = f.spawn(&server, ARGS).finish(0);
    assert_no_execution(&events);
    assert_model_saw(&server.finish()[1], "call-1", "invalid_arguments");
    assert!(f.list(true).is_empty());
    assert!(!f.marker().exists());
}

#[test]
fn sigint_cancels_the_wait_and_prevents_late_approval() {
    let f = Fixture::new();
    let server = LocalResponses::start(vec![invocation(1)]);
    let mut agent = f.spawn(&server, ARGS);
    let req = f.pending(&mut agent);
    agent.interrupt();
    let events = agent.finish(2);
    assert_eq!(events.last().unwrap()["outcome"]["status"], "cancelled");
    assert_no_execution(&events);
    assert_eq!(f.inspection(&req)["recovery"]["status"], "terminal");
    assert_eq!(server.finish().len(), 1);
    assert_closed(&f, &req, "cancelled");
}

#[test]
fn killed_worker_leaves_an_unresolved_tool_that_cannot_be_approved_or_resumed() {
    let f = Fixture::new();
    let server = LocalResponses::start(vec![invocation(1)]);
    let mut agent = f.spawn(&server, ARGS);
    let req = f.pending(&mut agent);
    agent.kill();
    let journal = f.inspection(&req);
    assert_eq!(journal["recovery"]["status"], "pending_tool");
    assert_eq!(
        journal["events"].as_array().unwrap().last().unwrap()["type"],
        "tool_started"
    );
    assert_closed(&f, &req, "interrupted");

    let resume = f.invoke(&["run", "resume", &req.run]);
    refused(&resume);
    assert!(
        String::from_utf8_lossy(&resume.stderr).contains("pending tool effect"),
        "{resume:?}"
    );
    let replay = f.agent(server.endpoint(), ARGS).output().unwrap();
    assert!(!replay.status.success());
    assert!(
        String::from_utf8_lossy(&replay.stderr).contains("pending_tool_effect"),
        "{replay:?}"
    );
    assert_eq!(f.inspection(&req), journal);
    assert_eq!(server.finish().len(), 1);
    assert!(!f.marker().exists());
}

#[test]
fn expiration_is_an_error_before_process_start_and_late_decisions_are_refused() {
    let f = Fixture::new();
    let server = super::server();
    let events = f
        .spawn(
            &server,
            &[
                "--dev",
                "--approve-commands",
                "--approval-timeout-ms",
                "100",
            ],
        )
        .finish(0);
    assert_no_execution(&events);
    assert_eq!(server.finish().len(), 2);
    let rows = f.list(true);
    assert_eq!(rows.len(), 1);
    let req = Request::parse(&rows[0]);
    assert_eq!(
        rows[0]["expires_at_ms"].as_u64().unwrap() - rows[0]["created_at_ms"].as_u64().unwrap(),
        100
    );
    assert_closed(&f, &req, "expired");
}

fn assert_closed(f: &Fixture, req: &Request, status: &str) {
    refused(&f.invoke(&req.args("approve")));
    refused(&f.invoke(&req.args("reject")));
    assert!(f.list(false).is_empty());
    assert_eq!(f.show(req)["status"], status);
    assert!(!f.marker().exists());
}

#[test]
fn resumed_private_review_uses_the_selected_private_root_and_a_new_wait() {
    let mut f = Fixture::new();
    f.git();
    fs::create_dir(&f.state).unwrap();
    let store = SqliteHubStore::open(f.state.join("hub.sqlite3")).unwrap();
    let guard = store.try_acquire_run_execution_guard().unwrap();
    let server = super::server();
    let events = f
        .spawn(
            &server,
            &[
                "--dev",
                "--review",
                "--approve-commands",
                "--approval-timeout-ms",
                "1000",
            ],
        )
        .finish(1);
    drop(guard);
    assert_eq!(events[0]["type"], "agent_checkpoint");
    let run = events[1]["run_id"].as_str().unwrap();
    let original = f.project.clone();
    f.project = events[0]["workspace"].as_str().unwrap().into();
    let mut agent = f.resume(&server, run);
    let req = f.pending(&mut agent);
    let detail = f.show(&req);
    assert_eq!(detail["workspace"], json!(&f.project));
    assert_eq!(
        detail["expires_at_ms"].as_u64().unwrap() - detail["created_at_ms"].as_u64().unwrap(),
        300_000
    );
    refused(
        &f.project_cli(&original)
            .args(req.args("approve"))
            .output()
            .unwrap(),
    );
    f.decide(&req, "reject");
    assert_no_execution(&agent.finish(0));
    assert_eq!(server.finish().len(), 2);
    assert!(!f.marker().exists() && !original.join("marker.txt").exists());
}

#[test]
fn structured_response_keeps_approval_and_the_actual_nonzero_process_exit() {
    let f = Fixture::new();
    let schema = json!({"type":"object","properties":{"answer":{"type":"string"}},
        "required":["answer"],"additionalProperties":false});
    fs::write(f.project.join("result.json"), schema.to_string()).unwrap();
    let command = json!({"program":"/bin/sh","argv":["-c","exit 7"],"cwd":"./","timeout_ms":5000});
    let server = LocalResponses::start(vec![
        tool_stream(1, "exec_command", &command),
        final_stream(r#"{"answer":"test failed"}"#),
    ]);
    let mut agent = f.spawn(
        &server,
        &[
            "--dev",
            "--approve-commands",
            "--response-schema",
            "result.json",
        ],
    );
    let req = f.pending(&mut agent);
    let detail = f.show(&req);
    assert_eq!(detail["timeout_ms"], 5000);
    assert_eq!(detail["cwd"], "./");
    f.decide(&req, "approve");
    let events = agent.finish(0);
    let result = super::tool_result(&events);
    assert_eq!(result["process_exit"], json!({"kind":"exited","code":7}));
    assert!(result["execution_evidence"].is_object());
    assert_eq!(f.show(&req)["status"], "finished");
    let requests = server.finish();
    assert!(
        requests
            .iter()
            .all(|r| r["text"]["format"]["type"] == "json_schema")
    );
    assert_model_saw(&requests[1], "call-1", "exit_code: 7");
}

#[test]
fn pending_polling_and_a_decision_survive_a_busy_writer() {
    use std::{thread, time::Duration};
    let f = Fixture::new();
    let server = super::server();
    let mut agent = f.spawn(&server, ARGS);
    let req = f.pending(&mut agent);
    let folder = fs::read_dir(f.state.join("command-approvals-v1"))
        .unwrap()
        .next()
        .unwrap()
        .unwrap()
        .path();
    let writer = fs::File::open(folder).unwrap();
    writer.try_lock().unwrap();
    thread::scope(|scope| {
        let decision = scope.spawn(|| f.decide(&req, "approve"));
        thread::sleep(Duration::from_millis(450));
        assert!(!f.marker().exists());
        agent.assert_waiting();
        assert_eq!(f.show(&req)["status"], "pending");
        drop(writer);
        assert_eq!(decision.join().unwrap()["status"], "approved");
    });
    agent.finish(0);
    assert_eq!(fs::read_to_string(f.marker()).unwrap(), "reviewed");
    assert_eq!(server.finish().len(), 2);
}
