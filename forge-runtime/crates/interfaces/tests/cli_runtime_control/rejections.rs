use forge_runtime_domain::{ConversationOwner, ConversationScope, HubStore, RunStore};
use serde_json::json;
use tempfile::TempDir;

use super::{Client, Fixture, create, model_task, resume, scoped, submit};

#[test]
fn control_is_an_explicit_service_option_and_accepts_no_privilege_switch() {
    let f = Fixture::new();
    for args in [
        "serve --model offline-test-model",
        "serve --control --model",
        "serve --control --dev",
        "serve --control --control",
        "sessions --control",
    ] {
        let output = f
            .command(&f.project)
            .arg("runtime")
            .args(args.split_ascii_whitespace())
            .output()
            .unwrap();
        assert_eq!(output.status.code(), Some(2), "{args}");
        assert!(output.stdout.is_empty());
    }
    assert!(!f.state.join("hub.sqlite3").exists());
}

#[test]
fn observation_rejects_every_control_method_even_for_a_visible_run() {
    let f = Fixture::new();
    let mut client = f.control();
    let session = client.session();
    let run = client.start(&submit(&session), false);
    client.terminal(&session, &run, "completed");
    client.close();

    let mut observer = f.observer();
    let mut fresh = submit(&session);
    fresh["key"] = json!("another-task");
    for request in [
        create("Not authorized", "another-session"),
        fresh,
        scoped("result", &session, &run),
        scoped("cancel", &session, &run),
        resume(&session, &run, 2),
    ] {
        observer.reject(&request);
    }
    let sessions = observer.data(&json!({"v":1,"id":"list","method":"sessions"}));
    assert_eq!(sessions["sessions"].as_array().unwrap().len(), 1);
    let runs = observer.data(&json!({"v":1,"id":"runs","method":"runs","conversation_id":session}));
    assert_eq!(runs["runs"].as_array().unwrap().len(), 1);
    assert_eq!(runs["runs"][0]["run_id"], run);
    observer.close();
}

#[test]
fn malformed_writes_do_not_initialize_the_hub_or_reinterpret_a_frame_suffix() {
    let f = Fixture::new();
    let mut client = f.control();
    let valid = create("No partial commit", "control-private-new-key").to_string();
    let mut oversized = vec![b' '; 16 * 1024 + 1];
    oversized.extend_from_slice(valid.as_bytes());
    oversized.extend_from_slice(b"\n\xff\n");
    client.send(&oversized);
    assert_eq!(client.failure()["error"], "request_too_large");
    client.failure();
    let duplicate = br#"{"v":1,"id":"dup","method":"create_session","key":"a","key":"b","title":"control-private-title"}"#;
    client.send(duplicate);
    client.send(b"\n");
    client.failure();
    for (field, value) in [
        ("v", json!(2)),
        ("id", json!("control-private!")),
        ("key", json!(null)),
        ("title", json!(" ")),
        ("prompt", json!("control-private-injected")),
        ("model", json!("untrusted")),
        ("project_id", json!("untrusted")),
        ("dev", json!(true)),
        ("limit", json!(1)),
    ] {
        let mut request = create("Not committed", "control-private-key");
        request[field] = value;
        client.reject(&request);
    }
    client.send(valid.as_bytes());
    client.eof();
    client.failure();
    client.close();
    assert!(!f.state.join("hub.sqlite3").exists());
}

#[test]
fn invalid_prompts_and_workspace_paths_never_seed_a_run() {
    let f = Fixture::new();
    let mut client = f.control();
    let session = client.session();
    client.reject(&model_task(&session));
    for (field, value) in [
        ("key", json!("")),
        ("prompt", json!("  ")),
        ("prompt", json!(null)),
        ("prompt", json!("control-private\0prompt")),
        ("read_path", json!("../control-private-file")),
        ("read_path", json!("/control-private-file")),
        ("read_path", json!(null)),
        ("read_path", json!("")),
        ("read_path", json!(r"..\control-private-file")),
        ("model", json!("untrusted")),
        ("dev", json!(true)),
        ("after_sequence", json!(2)),
        ("run_id", json!("untrusted")),
    ] {
        let mut request = submit(&session);
        request[field] = value;
        client.reject(&request);
    }
    let runs = client.data(&json!({"v":1,"id":"runs","method":"runs","conversation_id":session}));
    assert_eq!(runs["runs"], json!([]));
    client.close();
    assert!(f.store().list_prompts(None, 10).unwrap().is_empty());
}

#[test]
fn missing_model_credentials_fail_before_storing_any_user_input() {
    let f = Fixture::new();
    let mut setup = f.control();
    let session = setup.session();
    setup.close();
    let mut client = Client::open(
        f.command(&f.project)
            .env("OPENAI_BASE_URL", "http://127.0.0.1:9/v1")
            .args(["runtime", "serve", "--control", "--model", super::MODEL]),
    );
    client.reject(&model_task(&session));
    client.close();
    let store = f.store();
    assert!(store.list_runs(None, 10).unwrap().is_empty());
    assert!(store.list_prompts(None, 10).unwrap().is_empty());
}

#[test]
fn owned_global_and_foreign_project_sessions_cannot_receive_local_prompts() {
    let f = Fixture::new();
    let other = TempDir::new().unwrap();
    let mut client = f.control();
    let local = client.session();
    let store = f.store();
    let scope = store.conversation_by_id(&local).unwrap().unwrap().scope;
    let principal = ConversationOwner {
        issuer: "issuer".into(),
        subject: "subject".into(),
        tenant_id: "tenant".into(),
    };
    let owned = store
        .create_owned_conversation(&principal, &scope, "control-private-owned", "owned")
        .unwrap();
    let global = store
        .create_conversation(&ConversationScope::Global, "Global", "global")
        .unwrap();
    let foreign = store
        .open_project(&other.path().canonicalize().unwrap())
        .unwrap();
    let hidden = store
        .create_conversation(
            &ConversationScope::Project(foreign.id),
            "Foreign",
            "foreign",
        )
        .unwrap();
    for session in [owned, global, hidden] {
        client.reject(&submit(&session.id));
    }
    assert!(store.list_runs(None, 10).unwrap().is_empty());
    assert!(store.list_prompts(None, 10).unwrap().is_empty());

    let run = client.start(&submit(&local), false);
    client.terminal(&local, &run, "completed");
    let mut elsewhere =
        Client::open(
            f.command(other.path())
                .args(["runtime", "serve", "--control"]),
        );
    elsewhere.reject(&submit(&local));
    elsewhere.reject(&scoped("result", &local, &run));
    elsewhere.reject(&resume(&local, &run, 2));
    elsewhere.close();
    client.close();
}

#[test]
fn a_new_owner_hides_results_and_prevents_key_replay_on_the_same_connection() {
    let f = Fixture::new();
    let mut client = f.control();
    let session = client.session();
    let request = submit(&session);
    let run = client.start(&request, false);
    client.terminal(&session, &run, "completed");
    f.wait_for_idle();
    f.attach_owner(&session);
    client.reject(&scoped("result", &session, &run));
    client.reject(&request);
    client.reject(&create("Runtime control", "control-private-new-key"));
    let list = client.data(&json!({"v":1,"id":"again","method":"sessions"}));
    assert_eq!(list["sessions"], json!([]));
    client.close();
}
