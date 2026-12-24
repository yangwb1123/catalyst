//! Exercise local control through the public JSONL process boundary. Provider
//! tests use a loopback fixture with a response gate, never ambient credentials.
#![cfg(unix)]

#[path = "cli_runtime_control/client.rs"]
mod client;
#[path = "cli_runtime_control/command.rs"]
mod command;
#[path = "cli_runtime_control/rejections.rs"]
mod rejections;
#[allow(dead_code)]
#[path = "cli_agent_e2e_support/mod.rs"]
mod responses;

use client::{Client, Fixture, MODEL, PROMPT, create, resume, scoped, submit};
use forge_runtime_domain::{
    BeginRun, BeginRunWithPrompt, HubStore, Message, PROTOCOL_VERSION, RunStore, RuntimeEvent,
    RuntimeEventKind,
};
use responses::{LocalResponses, error_stream, final_stream};
use serde_json::{Value, json};

fn check_seed(f: &Fixture, session: &str, run: &str) {
    let store = f.store();
    let inspection = store.inspect_run(run).unwrap();
    assert_eq!(inspection.run.conversation_id, session);
    let prompts = store.list_prompts(Some(session), 10).unwrap();
    let users: Vec<_> = prompts.iter().filter(|p| p.role == "user").collect();
    assert_eq!(users.len(), 1);
    assert_eq!(users[0].id, inspection.run.prompt_id);
    assert_eq!(users[0].content, PROMPT);
    let events = inspection.events;
    assert_eq!(events[0].seq, 1);
    assert_eq!(events[1].seq, 2);
    assert_eq!(events[0].emitted_at_ms, inspection.run.created_at_ms);
    assert_eq!(events[1].emitted_at_ms, inspection.run.created_at_ms);
    assert!(matches!(&events[0].kind, RuntimeEventKind::RunStarted { prompt } if prompt == PROMPT));
    assert!(matches!(
        &events[1].kind,
        RuntimeEventKind::MessageCommitted { message: Message::User { text } } if text == PROMPT
    ));
}

// Reproduce a crash between committing the two-event seed and executing it.
// The execution profile comes from a real submission to the same Project.
fn seed_request(f: &Fixture, original: &str, digit: &str) -> BeginRunWithPrompt {
    let store = f.store();
    let source = store.inspect_run(original).unwrap().run;
    let suffix = digit.repeat(64);
    BeginRunWithPrompt {
        run: BeginRun {
            v: source.v,
            run_id: format!("rt1-{suffix}"),
            conversation_id: source.conversation_id,
            prompt_id: format!("prompt-{suffix}"),
            project_id: source.project_id,
            execution: source.execution,
            idempotency_key: format!("runtime-run-{suffix}"),
            created_at_ms: source.created_at_ms + 1,
        },
        prompt_content: PROMPT.to_owned(),
        prompt_idempotency_key: format!("runtime-prompt-{suffix}"),
    }
}

fn original_submission(f: &Fixture) -> (String, String) {
    let mut first = f.control();
    let session = first.session();
    let original = first.start(&submit(&session), false);
    first.terminal(&session, &original, "completed");
    first.close();
    f.wait_for_idle();
    (session, original)
}

#[test]
fn resume_requires_a_control_run_and_the_exact_incomplete_journal_head() {
    let f = Fixture::new();
    let (session, original) = original_submission(&f);
    let store = f.store();
    let mut request = seed_request(&f, &original, "b");
    request.run.idempotency_key = "ordinary-run".into();
    let ordinary = store.begin_run_with_prompt(&request).unwrap().run.run_id;
    let request = seed_request(&f, &original, "a");
    let pending = store.begin_run_with_prompt(&request).unwrap().run.run_id;
    let mut client = f.control();
    client.reject(&scoped("result", &session, &ordinary));
    client.reject(&resume(&session, &ordinary, 2));
    client.reject(&scoped("resume", &session, &pending));
    for wrong in [0, 1, 3] {
        client.reject(&resume(&session, &pending, wrong));
    }
    assert_eq!(store.inspect_run(&pending).unwrap().events.len(), 2);
    let receipt = client.data(&resume(&session, &pending, 2));
    assert_eq!(receipt["run_id"], pending);
    assert_eq!(receipt["after_sequence"], 2);
    client.terminal(&session, &pending, "completed");
    client.reject(&resume(&session, &pending, 2));
    client.close();
    assert_eq!(store.inspect_run(&ordinary).unwrap().events.len(), 2);
    assert!(store.inspect_run(&pending).unwrap().events.len() > 2);
    assert_eq!(store.list_runs(None, 10).unwrap().len(), 3);
}

#[test]
fn an_unrelated_prompt_key_excludes_an_otherwise_matching_control_run() {
    let f = Fixture::new();
    let (session, original) = original_submission(&f);
    let store = f.store();
    let mut request = seed_request(&f, &original, "c");
    request.prompt_idempotency_key = "ordinary-prompt".into();
    let run = store.begin_run_with_prompt(&request).unwrap().run.run_id;
    let mut client = f.control();
    let page = client.data(&scoped("events", &session, &run));
    assert_eq!(page["latest_sequence"], 2);
    client.reject(&scoped("result", &session, &run));
    client.reject(&scoped("cancel", &session, &run));
    client.reject(&resume(&session, &run, 2));
    client.close();
    assert_eq!(store.inspect_run(&run).unwrap().events.len(), 2);
}

#[test]
fn matching_control_keys_cannot_resume_a_single_run_started_event() {
    let f = Fixture::new();
    let (session, original) = original_submission(&f);
    let store = f.store();
    let mut request = seed_request(&f, &original, "d");
    let prompt = store
        .append_prompt(&session, "user", PROMPT, &request.prompt_idempotency_key)
        .unwrap();
    request.run.prompt_id = prompt.id;
    request.run.created_at_ms = prompt.created_at_ms;
    let run = store.begin_run(&request.run).unwrap().run.run_id;
    store
        .append_event(&RuntimeEvent {
            v: PROTOCOL_VERSION,
            session_id: session.clone(),
            run_id: run.clone(),
            seq: 1,
            emitted_at_ms: prompt.created_at_ms,
            kind: RuntimeEventKind::RunStarted {
                prompt: PROMPT.to_owned(),
            },
        })
        .unwrap();
    let before = store.inspect_run(&run).unwrap();
    assert_eq!(before.events.len(), 1);
    let mut client = f.control();
    client.reject(&resume(&session, &run, 1));
    client.close();
    assert_eq!(store.inspect_run(&run).unwrap(), before);
}

#[test]
fn submit_commits_the_seed_and_reconnect_replays_without_another_execution() {
    let f = Fixture::new();
    let mut first = f.control();
    let session = first.session();
    let mut task = submit(&session);
    let run = first.start(&task, false);
    check_seed(&f, &session, &run);
    first.close();

    let mut next = f.control();
    let completed = next.terminal(&session, &run, "completed");
    let answer = completed["answer"].as_str().unwrap();
    assert!(answer.contains("Read README.md successfully"));
    assert!(answer.contains("answer-marker"));
    assert_eq!(next.session(), session);
    next.reject(&create("Different", "control-private-new-key"));
    let before = f.store().inspect_run(&run).unwrap();
    task["id"] = json!("different-request");
    assert_eq!(next.start(&task, true), run);
    for (name, value) in [
        ("prompt", "control-private-drift"),
        ("read_path", "other.md"),
    ] {
        let mut drift = task.clone();
        drift[name] = json!(value);
        next.reject(&drift);
    }
    let events = next.data(&scoped("events", &session, &run));
    assert_eq!(events["status"], "completed");
    assert_eq!(events["latest_sequence"], before.events.len());
    next.reject(&resume(&session, &run, before.events.last().unwrap().seq));
    next.close();

    let store = f.store();
    assert_eq!(store.inspect_run(&run).unwrap(), before);
    assert_eq!(store.list_runs(None, 10).unwrap().len(), 1);
    let prompts = store.list_prompts(Some(&session), 10).unwrap();
    assert_eq!(prompts.len(), 2);
    assert!(
        prompts
            .iter()
            .any(|p| p.role == "assistant" && p.content == answer)
    );
}

fn model_task(session: &str) -> Value {
    let mut request = submit(session);
    request.as_object_mut().unwrap().remove("read_path");
    request
}

fn check_provider_request(requests: &[Value]) {
    assert_eq!(requests.len(), 1);
    let request = &requests[0];
    assert_eq!(request["model"], MODEL);
    assert_eq!(request["store"], false);
    let input = request["input"].as_array().unwrap();
    assert!(
        input
            .iter()
            .any(|item| item["role"] == "user" && item["content"] == PROMPT)
    );
    let names: Vec<_> = request["tools"]
        .as_array()
        .unwrap()
        .iter()
        .map(|tool| tool["name"].as_str().unwrap())
        .collect();
    assert!(names.contains(&"read_file"));
    assert!(
        names
            .iter()
            .all(|name| matches!(*name, "list_files" | "search_text" | "read_file"))
    );
}

fn assert_running(client: &mut Client, session: &str, run: &str) {
    let result = client.data(&scoped("result", session, run));
    assert_eq!(result["status"], "nonterminal");
    assert!(result.get("answer").is_none());
    let page = client.data(&scoped("events", session, run));
    assert_eq!(page["status"], "nonterminal");
    assert!(page["latest_sequence"].as_u64().unwrap() >= 2);
}

// Observe names only. An extra SQLite connection here could itself keep the
// sidecars alive and conceal the failure when the second client disconnects.
fn sidecar_identities(f: &Fixture) -> [(u64, u64); 2] {
    use std::os::unix::fs::MetadataExt;

    ["hub.sqlite3-wal", "hub.sqlite3-shm"].map(|name| {
        let metadata = f
            .state
            .join(name)
            .symlink_metadata()
            .unwrap_or_else(|error| panic!("worker lost {name}: {error}"));
        assert!(metadata.is_file());
        (metadata.dev(), metadata.ino())
    })
}

#[test]
fn concurrent_session_creation_preserves_the_active_workers_wal_and_shm() {
    let f = Fixture::new();
    let answer = "answer-marker after concurrent session creation";
    let (server, gate) = LocalResponses::start_gated(final_stream(answer));
    let mut first = f.model(server.endpoint());
    let session = first.session();
    let run = first.start(&model_task(&session), false);
    gate.wait_for_request();
    let before = sidecar_identities(&f);
    let mut second = f.control();
    let created = second.data(&create("Concurrent session", "concurrent-session"));
    let other = created["conversation_id"].as_str().unwrap();
    assert_ne!(other, session);
    assert_eq!(sidecar_identities(&f), before);
    second.close();
    assert_eq!(sidecar_identities(&f), before);

    gate.release();
    check_provider_request(&server.finish());
    let completed = first.terminal(&session, &run, "completed");
    assert_eq!(completed["answer"], answer);
    first.close();
    f.wait_for_idle();

    let store = f.store();
    assert!(store.conversation_by_id(other).unwrap().is_some());
    let prompts = store.list_prompts(None, 10).unwrap();
    assert_eq!(prompts.len(), 2);
    assert!(prompts.iter().all(|p| p.conversation_id == session));
    assert!(
        prompts
            .iter()
            .any(|p| p.role == "user" && p.content == PROMPT)
    );
    assert!(
        prompts
            .iter()
            .any(|p| p.role == "assistant" && p.content == answer)
    );
    let db = rusqlite::Connection::open_with_flags(
        f.state.join("hub.sqlite3"),
        rusqlite::OpenFlags::SQLITE_OPEN_READ_ONLY,
    )
    .unwrap();
    let integrity: String = db
        .query_row("PRAGMA integrity_check", [], |row| row.get(0))
        .unwrap();
    assert_eq!(integrity, "ok");
}

#[test]
fn a_detached_worker_survives_eof_and_another_client_can_cancel_only_that_run() {
    let f = Fixture::new();
    let (server, gate) = LocalResponses::start_gated(final_stream("control-private-unsent"));
    let mut first = f.model(server.endpoint());
    let session = first.session();
    let other = first.data(&create("Other", "other-session"));
    let other = other["conversation_id"].as_str().unwrap();
    first.reject(&submit(&session));
    let task = model_task(&session);
    let run = first.start(&task, false);
    gate.wait_for_request();
    first.close();

    let mut next = f.model(server.endpoint());
    assert_running(&mut next, &session, &run);
    assert_eq!(next.start(&task, true), run);
    let mut contender = task.clone();
    contender["key"] = json!("control-private-second-task");
    next.send(format!("{contender}\n").as_bytes());
    assert_eq!(next.failure()["error"], "busy");
    next.reject(&scoped("cancel", other, &run));
    next.reject(&scoped("result", other, &run));
    next.reject(&scoped("cancel", &session, "unknown-run"));
    assert_running(&mut next, &session, &run);
    let receipt = next.data(&scoped("cancel", &session, &run));
    assert_eq!(receipt["cancel_requested"], true);
    next.terminal(&session, &run, "cancelled");
    drop(gate);
    check_provider_request(&server.finish());
    assert_eq!(next.start(&task, true), run);
    next.close();
    let store = f.store();
    assert_eq!(store.list_runs(None, 10).unwrap().len(), 1);
    assert_eq!(store.list_prompts(None, 10).unwrap().len(), 1);
}

#[test]
fn a_model_answer_is_exposed_only_by_result_after_the_serving_process_exits() {
    let f = Fixture::new();
    let (server, gate) = LocalResponses::start_gated(final_stream("answer-marker from fixture"));
    let mut first = f.model(server.endpoint());
    let session = first.session();
    let run = first.start(&model_task(&session), false);
    gate.wait_for_request();
    first.close();
    let mut next = f.control();
    assert_running(&mut next, &session, &run);
    gate.release();
    let result = next.terminal(&session, &run, "completed");
    assert_eq!(result["answer"], "answer-marker from fixture");
    check_provider_request(&server.finish());
    next.close();

    let mut observer = f.observer();
    observer.reject(&scoped("result", &session, &run));
    let page = observer.data(&scoped("events", &session, &run));
    assert_eq!(page["status"], "completed");
    observer.close();
}

#[test]
fn provider_failure_returns_a_status_without_the_provider_error_or_an_answer() {
    let f = Fixture::new();
    let (server, gate) = LocalResponses::start_gated(error_stream("control-private-provider"));
    let mut client = f.model(server.endpoint());
    let session = client.session();
    let task = model_task(&session);
    let run = client.start(&task, false);
    gate.wait_for_request();
    gate.release();
    client.terminal(&session, &run, "failed");
    assert_eq!(client.start(&task, true), run);
    check_provider_request(&server.finish());
    client.close();
}

#[test]
fn ownership_change_during_the_final_provider_call_prevents_assistant_writeback() {
    let f = Fixture::new();
    let (server, gate) = LocalResponses::start_gated(final_stream("answer-marker from fixture"));
    let mut client = f.model(server.endpoint());
    let session = client.session();
    let run = client.start(&model_task(&session), false);
    gate.wait_for_request();
    assert_running(&mut client, &session, &run);
    f.attach_owner(&session);
    client.reject(&scoped("result", &session, &run));
    gate.release();
    check_provider_request(&server.finish());
    f.wait_for_idle();
    client.reject(&scoped("result", &session, &run));
    client.close();

    let legacy = f
        .command(&f.project)
        .args(["run", "resume", &run])
        .output()
        .unwrap();
    assert!(!legacy.status.success());
    let prompts = f.store().list_prompts(Some(&session), 10).unwrap();
    assert_eq!(prompts.len(), 1, "an owner-bound session received a reply");
    assert_eq!(prompts[0].role, "user");
    assert_eq!(prompts[0].content, PROMPT);
}

#[test]
fn escaped_answer_over_the_reply_budget_is_withheld_without_breaking_the_service() {
    let f = Fixture::new();
    let answer = format!("answer-marker{}", "\n".repeat(66_000));
    let (server, gate) = LocalResponses::start_gated(final_stream(&answer));
    let mut client = f.model(server.endpoint());
    let session = client.session();
    let run = client.start(&model_task(&session), false);
    gate.wait_for_request();
    gate.release();
    check_provider_request(&server.finish());

    let mut events = scoped("events", &session, &run);
    events["wait_ms"] = json!(1000);
    for _ in 0..16 {
        let page = client.data(&events);
        if page["status"] == "completed" {
            break;
        }
        assert_eq!(page["status"], "nonterminal");
        events["cursor"] = page["next_cursor"].clone();
    }
    let result = scoped("result", &session, &run);
    client.send(format!("{result}\n").as_bytes());
    assert_eq!(client.failure()["error"], "result_too_large");
    assert_eq!(client.data(&events)["status"], "completed");
    client.close();
}

// A receipt is a read. Even after the prior worker has gone away, replay
// must not recreate an execution lock or require a writable Hub opening.
#[test]
fn a_terminal_submission_replays_without_opening_an_execution_slot() {
    let f = Fixture::new();
    let (session, run) = original_submission(&f);
    let lock = f.state.join("hub.sqlite3.run-execution.lock");
    std::fs::remove_file(&lock).unwrap();
    let mut client = f.control();
    assert_eq!(client.start(&submit(&session), true), run);
    client.close();
    assert!(!lock.try_exists().unwrap());
}
