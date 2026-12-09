mod cli_intent_run_support;
#[path = "cli_intent_run/execution.rs"]
mod execution;
#[path = "cli_intent_run/explanation.rs"]
mod explanation;
#[path = "cli_intent_run/failure_privacy.rs"]
mod failure_privacy;
#[path = "cli_intent_run/network_boundary.rs"]
mod network_boundary;
#[path = "cli_intent_run/project_lookup.rs"]
mod project_lookup;
#[path = "cli_intent_run/runtime_boundary.rs"]
mod runtime_boundary;

use std::fs;

use forge_runtime_domain::{HubStore, RunOutcome, RunRecoveryState, RunStore, RuntimeEventKind};
use serde_json::{Value, json};

use cli_intent_run_support::{
    Fixture, assert_rejected, digest_hex, json_output, wait_until_expired,
};

#[test]
fn profile_inspection_is_content_free_and_accepts_one_optional_lf() {
    let fixture = Fixture::new(60_000);
    let canonical = fixture.profile.to_bytes().unwrap();
    let expected = json!({
        "v": 1, "type": "intent_run_profile", "profile_id": fixture.profile.profile_id,
        "profile_sha256": digest_hex(&canonical), "external_effects": false,
    });
    for bytes in [canonical.clone(), [canonical, vec![b'\n']].concat()] {
        fs::write(&fixture.profile_path, bytes).unwrap();
        let output = fixture.invoke(&[
            "--json",
            "run",
            "intent-profile",
            fixture.profile_path.to_str().unwrap(),
        ]);
        assert_eq!(json_output(&output), expected);
        fixture.assert_no_run();
    }
}

#[test]
fn prepare_requires_explicit_resume_and_replays_the_same_completed_run() {
    let fixture = Fixture::new(60_000);
    fs::remove_file(fixture.project.join("README.md")).unwrap();
    let first = json_output(&fixture.prepare());
    let run_id = first["run_id"].as_str().expect("Run ID");
    assert_prepared(
        &first,
        &fixture.intent_id,
        run_id,
        "created",
        "ready_to_resume",
        2,
    );
    assert_seed_only(&fixture, run_id);
    assert_eq!(fixture.prompts().len(), 1);
    let replay = json_output(&fixture.prepare());
    assert_prepared(
        &replay,
        &fixture.intent_id,
        run_id,
        "replayed",
        "ready_to_resume",
        2,
    );
    fs::write(
        fixture.project.join("README.md"),
        "Restored before explicit resume\n",
    )
    .unwrap();
    resume_offline(&fixture, run_id);
    assert_completed_replay(&fixture, run_id);
}

#[test]
fn a_foreign_owner_cannot_prepare_the_pending_intent() {
    let fixture = Fixture::new(60_000);
    let foreign = json!({
        "issuer": fixture.owner.issuer, "subject": "foreign-account",
        "tenant_id": fixture.owner.tenant_id,
    });
    fs::write(&fixture.owner_path, serde_json::to_vec(&foreign).unwrap()).unwrap();
    assert_rejected(&fixture.prepare());
    fixture.assert_no_run();
}

#[test]
fn changed_profile_bytes_cannot_reuse_the_admitted_digest() {
    let fixture = Fixture::new(60_000);
    let mut changed = fixture.profile.clone();
    changed
        .execution
        .system_prompt
        .push_str(" Changed after admission.");
    fs::write(&fixture.profile_path, changed.to_bytes().unwrap()).unwrap();
    assert_rejected(&fixture.prepare());
    fixture.assert_no_run();
}

#[test]
fn an_expired_grant_cannot_prepare_a_previously_admitted_intent() {
    let fixture = Fixture::new(2_000);
    wait_until_expired(&fixture);
    assert_rejected(&fixture.prepare());
    fixture.assert_no_run();
}

#[test]
fn a_revoked_grant_cannot_prepare_a_previously_admitted_intent() {
    let fixture = Fixture::new(60_000);
    fixture
        .store()
        .revoke_project_execution_consent(
            &fixture.owner,
            &fixture.grant_id,
            "revoke-before-prepare",
        )
        .expect("revoke exact grant");
    assert_rejected(&fixture.prepare());
    fixture.assert_no_run();
}

#[test]
fn malformed_inputs_and_missing_cli_arguments_never_create_a_run() {
    let fixture = Fixture::new(60_000);
    let original = fixture.profile.to_bytes().unwrap();
    let malformed = [
        b"{}".to_vec(),
        [original.clone(), b"\n\n".to_vec()].concat(),
        serde_json::to_vec_pretty(&fixture.profile).unwrap(),
        vec![0xff],
    ];
    for bytes in malformed {
        fs::write(&fixture.profile_path, bytes).unwrap();
        assert_rejected(&fixture.prepare());
    }
    fs::write(&fixture.profile_path, original).unwrap();
    fs::write(&fixture.owner_path, b"{\"issuer\":\"x\",\"subject\":\"x\"}").unwrap();
    assert_rejected(&fixture.prepare());
    assert_rejected(&fixture.invoke(&["run", "prepare-intent", &fixture.intent_id]));
    fixture.assert_no_run();
}

fn assert_prepared(
    value: &Value,
    intent_id: &str,
    run_id: &str,
    disposition: &str,
    state: &str,
    events: usize,
) {
    assert_eq!(
        value,
        &json!({
            "v": 1, "type": "intent_run_prepared", "intent_id": intent_id,
            "run_id": run_id, "disposition": disposition, "state": state,
            "journal_events": events, "resume_required": state == "ready_to_resume",
            "external_effects": false,
        })
    );
}

fn assert_seed_only(fixture: &Fixture, run_id: &str) {
    let inspection = fixture.store().inspect_run(run_id).unwrap();
    assert_eq!(inspection.events.len(), 2);
    assert!(matches!(
        inspection.events[0].kind,
        RuntimeEventKind::RunStarted { .. }
    ));
    assert!(matches!(
        inspection.events[1].kind,
        RuntimeEventKind::MessageCommitted { .. }
    ));
    assert_eq!(inspection.recovery.state, RunRecoveryState::Incomplete);
}

fn resume_offline(fixture: &Fixture, run_id: &str) {
    let output = fixture.invoke(&[
        "-C",
        fixture.project.to_str().unwrap(),
        "run",
        "resume",
        run_id,
    ]);
    assert!(
        output.status.success(),
        "resume failed: {}",
        String::from_utf8_lossy(&output.stderr)
    );
    let events: Vec<Value> = String::from_utf8(output.stdout)
        .unwrap()
        .lines()
        .map(|line| serde_json::from_str(line).unwrap())
        .collect();
    assert_eq!(events.last().unwrap()["type"], "run_finished");
    assert_eq!(events.last().unwrap()["outcome"]["status"], "completed");
}

fn assert_completed_replay(fixture: &Fixture, run_id: &str) {
    let before = fixture.store().inspect_run(run_id).unwrap();
    assert!(matches!(
        before.recovery.state,
        RunRecoveryState::Terminal {
            outcome: RunOutcome::Completed { .. },
        }
    ));
    let tools = before
        .events
        .iter()
        .filter(|event| matches!(event.kind, RuntimeEventKind::ToolStarted { .. }))
        .count();
    assert_eq!(tools, 1);
    let prompts = fixture.prompts();
    assert_eq!(prompts.len(), 2);
    assert_eq!(
        prompts
            .iter()
            .filter(|prompt| prompt.role == "assistant")
            .count(),
        1
    );
    let replay = json_output(&fixture.prepare());
    assert_prepared(
        &replay,
        &fixture.intent_id,
        run_id,
        "replayed",
        "terminal",
        before.events.len(),
    );
    assert_eq!(fixture.store().inspect_run(run_id).unwrap(), before);
    assert_eq!(fixture.prompts(), prompts);
    assert_eq!(
        fixture
            .store()
            .list_runs(Some(&fixture.conversation_id), 10)
            .unwrap()
            .len(),
        1
    );
}

#[test]
fn unprepared_intent_can_be_observed_and_cancelled_without_workspace_or_profile() {
    let fixture = Fixture::new(60_000);
    let listed = json_output(&queue_command(&fixture, "list-intents", &[]));
    assert_eq!(listed["page"]["intents"].as_array().unwrap().len(), 1);
    assert_eq!(listed["page"]["intents"][0]["preparation"], "unprepared");
    assert_private_metadata(&fixture, &listed);
    fs::remove_dir_all(&fixture.project).unwrap();
    fs::remove_file(&fixture.profile_path).unwrap();
    let first = json_output(&queue_command(&fixture, "cancel-intent", &[]));
    assert_eq!(first["cancellation"]["disposition"], "cancelled");
    assert!(first["cancellation"]["run_id"].is_null());
    let repeated = json_output(&queue_command(&fixture, "cancel-intent", &[]));
    assert_eq!(repeated["cancellation"]["disposition"], "replayed");
    assert_eq!(
        first["cancellation"]["cancelled_at_ms"],
        repeated["cancellation"]["cancelled_at_ms"]
    );
    let observed = json_output(&queue_command(&fixture, "show-intent", &[]));
    assert_eq!(observed["intent"]["preparation"], "cancelled");
    assert_eq!(observed["intent"]["admission"]["status"], "pending");
    assert_private_metadata(&fixture, &observed);
    fixture.assert_no_run();
    fs::create_dir(&fixture.project).unwrap();
    fs::write(&fixture.profile_path, fixture.profile.to_bytes().unwrap()).unwrap();
    assert_rejected(&fixture.prepare());
    fixture.assert_no_run();
}

#[test]
fn prepared_cancellation_is_durable_after_revocation_and_blocks_resume_effects() {
    let fixture = Fixture::new(60_000);
    let prepared = json_output(&fixture.prepare());
    let run_id = prepared["run_id"].as_str().unwrap();
    fixture
        .store()
        .revoke_project_execution_consent(&fixture.owner, &fixture.grant_id, "revoke")
        .unwrap();
    let cancelled = json_output(&queue_command(&fixture, "cancel-intent", &[]));
    assert_eq!(cancelled["cancellation"]["run_id"], run_id);
    let before = fixture.store().inspect_run(run_id).unwrap();
    assert_eq!(before.events.len(), 3);
    assert_eq!(
        before.recovery.state,
        RunRecoveryState::Terminal {
            outcome: RunOutcome::Cancelled
        }
    );
    let observed = json_output(&queue_command(&fixture, "show-intent", &[]));
    assert_eq!(observed["intent"]["run"]["status"], "cancelled");
    assert_eq!(observed["intent"]["preparation"], "cancelled");
    assert_private_metadata(&fixture, &observed);
    let replay = json_output(&fixture.prepare());
    assert_eq!(replay["state"], "terminal");
    assert_rejected(&fixture.invoke(&[
        "-C",
        fixture.project.to_str().unwrap(),
        "run",
        "resume",
        run_id,
    ]));
    assert_eq!(fixture.store().inspect_run(run_id).unwrap(), before);
    assert_eq!(fixture.prompts().len(), 1);
}

#[test]
fn cancellation_respects_execution_lock_and_completed_run_without_false_success() {
    let fixture = Fixture::new(60_000);
    let prepared = json_output(&fixture.prepare());
    let run_id = prepared["run_id"].as_str().unwrap();
    let guard = fixture.store().try_acquire_run_execution_guard().unwrap();
    assert_rejected(&queue_command(&fixture, "cancel-intent", &[]));
    assert_seed_only(&fixture, run_id);
    drop(guard);
    resume_offline(&fixture, run_id);
    let before = fixture.store().inspect_run(run_id).unwrap();
    assert_rejected(&queue_command(&fixture, "cancel-intent", &[]));
    let observed = json_output(&queue_command(&fixture, "show-intent", &[]));
    assert_eq!(observed["intent"]["preparation"], "prepared");
    assert_eq!(observed["intent"]["run"]["status"], "completed");
    assert_private_metadata(&fixture, &observed);
    assert_eq!(fixture.store().inspect_run(run_id).unwrap(), before);
}

#[test]
fn queue_cursor_and_foreign_owner_do_not_expose_intents() {
    let fixture = Fixture::new(60_000);
    let first = json_output(&queue_command(&fixture, "list-intents", &["--limit", "1"]));
    let admission = &first["page"]["intents"][0]["admission"];
    let cursor = format!(
        "{}:{}",
        admission["submitted_at_ms"],
        admission["intent_id"].as_str().unwrap()
    );
    let empty = json_output(&queue_command(
        &fixture,
        "list-intents",
        &["--before", &cursor],
    ));
    assert!(empty["page"]["intents"].as_array().unwrap().is_empty());
    let mut foreign = fixture.owner.clone();
    foreign.subject = "foreign account".into();
    fs::write(&fixture.owner_path, serde_json::to_vec(&foreign).unwrap()).unwrap();
    let empty = json_output(&queue_command(&fixture, "list-intents", &[]));
    assert!(empty["page"]["intents"].as_array().unwrap().is_empty());
    assert_rejected(&queue_command(&fixture, "show-intent", &[]));
    assert_rejected(&queue_command(&fixture, "cancel-intent", &[]));
    fixture.assert_no_run();
}

fn queue_command(fixture: &Fixture, operation: &str, extras: &[&str]) -> std::process::Output {
    let mut arguments = vec![
        "--json",
        "-C",
        fixture.project.to_str().unwrap(),
        "run",
        operation,
    ];
    if operation != "list-intents" {
        arguments.push(&fixture.intent_id);
    }
    arguments.extend(["--owner", fixture.owner_path.to_str().unwrap()]);
    arguments.extend_from_slice(extras);
    fixture.invoke(&arguments)
}

fn assert_private_metadata(fixture: &Fixture, value: &Value) {
    let rendered = serde_json::to_string(value).unwrap();
    for private in [
        fixture.owner.issuer.as_str(),
        fixture.owner.subject.as_str(),
        fixture.owner.tenant_id.as_str(),
        fixture.profile.execution.system_prompt.as_str(),
        fixture.project.to_str().unwrap(),
        "Inspect the offline README fixture",
        "Offline intent fixture",
    ] {
        assert!(!rendered.contains(private), "metadata disclosed content");
    }
}
