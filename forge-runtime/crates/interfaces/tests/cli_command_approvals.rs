#![cfg(unix)]

#[path = "cli_command_approvals/boundaries.rs"]
mod boundaries;
#[path = "cli_agent_e2e_support/mod.rs"]
#[allow(dead_code)]
mod e2e_support;
#[path = "cli_command_approvals/fixture.rs"]
mod fixture;

use std::{fs, path::Path, sync::Barrier, thread};

use e2e_support::{LocalResponses, final_stream, tool_stream};
use fixture::{ARGS, Fixture, Request, SCRIPT, invocation, json_output, refused};
use serde_json::{Value, json};

fn server() -> LocalResponses {
    LocalResponses::start(vec![invocation(1), final_stream("done")])
}

fn tool_result(events: &[Value]) -> &Value {
    let mut results = events.iter().filter(|e| e["type"] == "tool_finished");
    let result = results.next().unwrap();
    assert_eq!(result["call_id"], "call-1");
    assert_eq!(result["name"], "exec_command");
    assert!(results.next().is_none());
    result
}

fn assert_no_execution(events: &[Value]) {
    let result = tool_result(events);
    assert_eq!(result["is_error"], true);
    assert!(result["execution_evidence"].is_null());
    assert!(result["process_exit"].is_null());
}

fn assert_model_saw(request: &Value, call: &str, text: &str) {
    let output = request["input"]
        .as_array()
        .unwrap()
        .iter()
        .find(|item| item["type"] == "function_call_output" && item["call_id"] == call)
        .expect("tool result forwarded to the next turn");
    assert!(
        output["output"].as_str().unwrap().contains(text),
        "{output}"
    );
}

fn assert_review(f: &Fixture, req: &Request) {
    let shown = f.show(req);
    assert_eq!(shown["type"], "command_approval");
    assert_eq!(shown["command_id"], req.id);
    assert_eq!(shown["command_sha256"], req.digest);
    assert_eq!(shown["status"], "pending");
    assert_eq!(shown["run_id"], req.run);
    assert_eq!(shown["tool_started_sequence"], req.seq);
    assert_eq!(shown["tool_call_id"], "call-1");
    assert_eq!(shown["program"], "/bin/sh");
    assert_eq!(shown["argv"], json!(["-c", SCRIPT]));
    assert_eq!(shown["cwd"], ".");
    assert_eq!(shown["timeout_ms"], 5000);
    assert_eq!(shown["workspace"], json!(f.project.canonicalize().unwrap()));
    let journal = f.inspection(req);
    let last = journal["events"].as_array().unwrap().last().unwrap();
    assert_eq!(last["type"], "tool_started");
    assert_eq!(last["seq"], req.seq);
    assert_eq!(last["call"]["id"], shown["tool_call_id"]);
    assert_eq!(last["call"]["arguments"]["argv"], shown["argv"]);
    let explanation = &f.run_json(req, "explain")["explanation"];
    assert_eq!(explanation["recovery"]["status"], "pending_tool");
    assert_eq!(explanation["continuation"]["safe"], false);
    let scope = &explanation["authorization"]["process"]["scope"][0];
    assert!(
        scope.as_str().unwrap().contains("approval required"),
        "{scope}"
    );
    assert!(!f.marker().exists());
}

#[test]
fn approved_command_runs_once_and_receipt_and_run_replay_are_read_only() {
    let f = Fixture::new();
    let server = server();
    let mut agent = f.spawn(&server, ARGS);
    let req = f.pending(&mut agent);
    assert_review(&f, &req);

    let receipt = f.decide(&req, "approve");
    assert_eq!(receipt["status"], "approved");
    assert_eq!(receipt["replayed"], false);
    let events = agent.finish(0);
    assert_eq!(events[0]["type"], "agent_started");
    assert_eq!(events[0]["command_approval_required"], true);
    assert_eq!(events[0]["run_id"], req.run);
    let result = tool_result(&events);
    assert_eq!(result["is_error"], false);
    assert_eq!(result["process_exit"], json!({"kind":"exited","code":0}));
    assert!(result["execution_evidence"].is_object());
    assert_eq!(f.show(&req)["status"], "finished");
    assert!(f.list(false).is_empty());
    assert_eq!(f.list(true)[0]["status"], "finished");

    let journal = f.inspection(&req);
    assert_eq!(journal["recovery"]["status"], "terminal");
    let replay = f.decide(&req, "approve");
    assert_eq!(replay["status"], "approved");
    assert_eq!(replay["replayed"], true);
    assert_eq!(replay["decided_at_ms"], receipt["decided_at_ms"]);
    refused(&f.invoke(&req.args("reject")));
    let retry = f.spawn(&server, ARGS).finish(0);
    assert_eq!(json!(retry), journal["events"]);
    let drift = f.agent(server.endpoint(), &["--dev"]).output().unwrap();
    refused(&drift);
    assert_eq!(
        serde_json::from_slice::<Value>(&drift.stderr).unwrap(),
        json!({"type":"agent_failed","code":"idempotency_conflict"})
    );
    assert_eq!(f.inspection(&req), journal);
    assert_eq!(f.list(true).len(), 1);
    assert_eq!(fs::read_to_string(f.marker()).unwrap(), "reviewed");
    assert_model_saw(&server.finish()[1], "call-1", "exit_code: 0");
}

#[test]
fn rejection_reaches_the_next_turn_without_process_or_execution_evidence() {
    let f = Fixture::new();
    let server = server();
    let mut agent = f.spawn(&server, ARGS);
    let req = f.pending(&mut agent);
    let receipt = f.decide(&req, "reject");
    assert_eq!(receipt["status"], "rejected");
    assert_eq!(receipt["replayed"], false);
    let events = agent.finish(0);
    assert_no_execution(&events);
    assert_eq!(events.last().unwrap()["outcome"]["status"], "completed");
    assert_model_saw(&server.finish()[1], "call-1", "command_rejected:");
    assert_eq!(f.decide(&req, "reject")["replayed"], true);
    refused(&f.invoke(&req.args("approve")));
    assert!(f.list(false).is_empty());
    assert_eq!(f.show(&req)["status"], "rejected");
    let journal = f.inspection(&req);
    assert_no_execution(journal["events"].as_array().unwrap());
    assert!(!f.marker().exists());
}

#[test]
fn identical_command_in_a_later_turn_needs_a_fresh_confirmation() {
    let f = Fixture::new();
    let server = LocalResponses::start(vec![invocation(1), invocation(2), final_stream("done")]);
    let mut agent = f.spawn(&server, ARGS);
    let first = f.pending(&mut agent);
    f.decide(&first, "approve");
    let second = f.pending(&mut agent);
    assert_eq!(second.run, first.run);
    assert_ne!(first.id, second.id);
    assert_ne!(first.digest, second.digest);
    assert!(second.seq > first.seq);
    assert_eq!(f.show(&second)["tool_call_id"], "call-2");
    let mut wrong = second.args("approve");
    wrong[4] = &first.digest;
    refused(&f.invoke(&wrong));
    assert_eq!(f.decide(&first, "approve")["replayed"], true);
    assert_eq!(f.pending(&mut agent).id, second.id);
    f.decide(&second, "reject");
    agent.finish(0);
    assert_eq!(fs::read_to_string(f.marker()).unwrap(), "reviewed");
    assert_eq!(f.list(true).len(), 2);
    let requests = server.finish();
    assert_model_saw(&requests[1], "call-1", "exit_code: 0");
    assert_model_saw(&requests[2], "call-2", "command_rejected:");
}

#[test]
fn wrong_workspace_wrong_hash_and_missing_confirmation_leave_the_gate_closed() {
    let f = Fixture::new();
    let server = server();
    let mut agent = f.spawn(&server, ARGS);
    let req = f.pending(&mut agent);
    let other = f.root.path().join("other");
    fs::create_dir(&other).unwrap();
    let list = f
        .project_cli(&other)
        .args(["approvals", "commands", "--all"])
        .output()
        .unwrap();
    assert_eq!(json_output(&list)["commands"], json!([]));
    for args in [
        &["approvals", "command", &req.id][..],
        &req.args("approve"),
        &req.args("reject"),
    ] {
        refused(&f.project_cli(&other).args(args).output().unwrap());
    }
    let mut changed = req.digest.clone();
    changed.replace_range(
        ..1,
        if req.digest.starts_with('0') {
            "1"
        } else {
            "0"
        },
    );
    for op in ["approve", "reject"] {
        refused(&f.invoke(&["approvals", op, &req.id]));
        refused(&f.invoke(&["approvals", op, &req.id, "--confirm", &changed]));
    }
    refused(&f.invoke(&["approvals", "show", &req.id]));
    assert_eq!(f.pending(&mut agent).id, req.id);
    assert_review(&f, &req);
    f.decide(&req, "reject");
    agent.finish(0);
    assert_eq!(server.finish().len(), 2);
    assert!(!f.marker().exists());
}

#[test]
fn conflicting_decisions_have_exactly_one_winner() {
    let f = Fixture::new();
    let server = server();
    let mut agent = f.spawn(&server, ARGS);
    let req = f.pending(&mut agent);
    let barrier = Barrier::new(2);
    let decide = |op| {
        barrier.wait();
        f.invoke(&req.args(op))
    };
    let (approve, reject) = thread::scope(|scope| {
        let a = scope.spawn(|| decide("approve"));
        let b = decide("reject");
        (a.join().unwrap(), b)
    });
    let approved = approve.status.success();
    let (winner, loser) = if approved {
        (&approve, &reject)
    } else {
        (&reject, &approve)
    };
    let receipt = json_output(winner);
    assert_eq!(
        receipt["status"],
        if approved { "approved" } else { "rejected" }
    );
    assert_eq!(receipt["replayed"], false);
    refused(loser);
    let events = agent.finish(0);
    if approved {
        assert_eq!(fs::read_to_string(f.marker()).unwrap(), "reviewed");
    } else {
        assert_no_execution(&events);
        assert!(!f.marker().exists());
    }
    assert_eq!(server.finish().len(), 2);
}

#[test]
fn command_approval_for_a_review_targets_only_the_private_workspace() {
    let f = Fixture::new();
    f.git();
    let server = server();
    let mut agent = f.spawn(&server, &["--dev", "--review", "--approve-commands"]);
    let req = f.pending(&mut agent);
    let shown = f.show(&req);
    let work = Path::new(shown["workspace"].as_str().unwrap());
    assert!(!work.starts_with(f.project.canonicalize().unwrap()));
    assert!(work.join(".git").is_dir());
    assert_eq!(
        fs::read(work.join("note.txt")).unwrap(),
        fs::read(f.project.join("note.txt")).unwrap()
    );
    assert!(!work.join("marker.txt").exists());
    f.decide(&req, "approve");
    agent.finish(0);
    assert_eq!(
        fs::read_to_string(work.join("marker.txt")).unwrap(),
        "reviewed"
    );
    assert!(!f.marker().exists());
    assert_eq!(f.show(&req)["status"], "finished");
    assert_eq!(server.finish().len(), 2);
}
