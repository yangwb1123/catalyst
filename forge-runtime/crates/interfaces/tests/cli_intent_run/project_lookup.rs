use std::{fs, path::Path, process::Output};

use forge_runtime_domain::{ConversationScope, HubStore, RunStore};
use rusqlite::{Connection, params};
use serde_json::Value;

use super::{Fixture, assert_private_metadata, assert_rejected, json_output, queue_command};

const READ_OPERATIONS: [&str; 3] = ["list-intents", "show-intent", "explain-intent"];
const ALL_OPERATIONS: [&str; 6] = [
    "list-intents",
    "show-intent",
    "explain-intent",
    "cancel-intent",
    "prepare-intent",
    "execute-intent",
];

#[test]
fn queue_commands_do_not_decode_unrelated_projects_or_conversations() {
    let fixture = Fixture::new(60_000);
    corrupt_unrelated_metadata(&fixture);

    for operation in READ_OPERATIONS {
        let value = json_output(&queue_command(&fixture, operation, &[]));
        assert_selected_intent(&fixture, operation, &value);
        assert_private_metadata(&fixture, &value);
    }
    let cancelled = json_output(&queue_command(&fixture, "cancel-intent", &[]));
    assert_eq!(cancelled["cancellation"]["disposition"], "cancelled");
    assert_eq!(cancelled["cancellation"]["intent_id"], fixture.intent_id);
    assert_private_metadata(&fixture, &cancelled);
    fixture.assert_no_run();
}

#[test]
fn execution_commands_do_not_decode_unrelated_projects_or_conversations() {
    for operation in ["prepare-intent", "execute-intent"] {
        let fixture = Fixture::new(60_000);
        corrupt_unrelated_metadata(&fixture);

        let value = json_output(&at_project(&fixture, operation, &fixture.project));
        assert_eq!(value["intent_id"], fixture.intent_id);
        assert_eq!(
            value["state"],
            if operation == "prepare-intent" {
                "ready_to_resume"
            } else {
                "completed"
            }
        );
        assert_eq!(
            fixture
                .store()
                .list_runs(Some(&fixture.conversation_id), 10)
                .unwrap()
                .len(),
            1
        );
        assert_eq!(
            fixture.prompts().len(),
            if operation == "prepare-intent" { 1 } else { 2 }
        );
        assert_private_metadata(&fixture, &value);
    }
}

#[test]
fn unknown_project_selection_never_registers_a_project_or_prepares_a_run() {
    let fixture = Fixture::new(60_000);
    let unknown = fixture.root.path().join("unregistered");
    fs::create_dir(&unknown).unwrap();
    fs::write(unknown.join("README.md"), "Unregistered offline fixture\n").unwrap();
    let unknown = unknown.canonicalize().unwrap();
    let before = fixture
        .store()
        .snapshot(&ConversationScope::Global)
        .unwrap();

    for operation in ALL_OPERATIONS {
        let output = at_project(&fixture, operation, &unknown);
        assert_input_rejected(operation, &output);
    }

    assert_eq!(
        fixture
            .store()
            .snapshot(&ConversationScope::Global)
            .unwrap(),
        before
    );
    fixture.assert_no_run();
}

#[test]
fn historical_queries_resolve_deleted_workspace_while_a_writer_holds_the_hub() {
    let fixture = Fixture::new(60_000);
    let prepared = json_output(&fixture.prepare());
    let run_id = prepared["run_id"].as_str().unwrap();
    let before = fixture.store().inspect_run(run_id).unwrap();
    let prompts = fixture.prompts();
    fs::remove_dir_all(&fixture.project).unwrap();
    fs::remove_file(&fixture.profile_path).unwrap();
    let aliases = [
        fixture.project.clone(),
        fixture.project.parent().unwrap().join("./project"),
        std::path::PathBuf::from(format!(
            "{}//project/",
            fixture.project.parent().unwrap().display()
        )),
    ];
    let blocker = Connection::open(fixture.state.join("hub.sqlite3")).unwrap();
    blocker.execute_batch("BEGIN IMMEDIATE").unwrap();

    for path in &aliases {
        for operation in READ_OPERATIONS {
            let value = json_output(&at_project(&fixture, operation, path));
            assert_selected_intent(&fixture, operation, &value);
            assert_eq!(value["external_effects"], false);
            assert_private_metadata(&fixture, &value);
        }
    }
    for invalid in [
        fixture.project.parent().unwrap().join("unused/../project"),
        std::path::PathBuf::from("project"),
    ] {
        for operation in READ_OPERATIONS {
            assert_rejected(&at_project(&fixture, operation, &invalid));
        }
    }

    blocker.execute_batch("ROLLBACK").unwrap();
    assert_eq!(fixture.store().inspect_run(run_id).unwrap(), before);
    assert_eq!(fixture.prompts(), prompts);
}

#[test]
fn read_queries_never_upgrade_a_valid_old_schema_or_create_missing_state() {
    let fixture = Fixture::new(60_000);
    let database = fixture.state.join("hub.sqlite3");
    let connection = Connection::open(&database).unwrap();
    connection
        .execute_batch(
            "DROP TABLE local_intent_cancellations;
             DROP INDEX pending_run_intents_owner_project_page;
             PRAGMA user_version=35;",
        )
        .unwrap();
    drop(connection);
    let before = fs::read(&database).unwrap();
    let error = forge_runtime_infrastructure::SqliteHubStore::open_existing_current_live_read_only(
        &database,
    )
    .expect_err("fixture is a valid older schema requiring upgrade");
    assert!(error.to_string().contains("valid v35; upgrade required"));

    for operation in READ_OPERATIONS {
        let output = at_project(&fixture, operation, &fixture.project);
        assert_input_rejected(operation, &output);
        assert_eq!(fs::read(&database).unwrap(), before);
        assert!(!fixture.state.join("backups").exists());
    }
    let unchanged = Connection::open(&database).unwrap();
    let version: i64 = unchanged
        .pragma_query_value(None, "user_version", |row| row.get(0))
        .unwrap();
    assert_eq!(version, 35);
    drop(unchanged);

    fs::rename(&fixture.state, fixture.root.path().join("original-state")).unwrap();
    for operation in READ_OPERATIONS {
        assert_rejected(&at_project(&fixture, operation, &fixture.project));
        assert!(!fixture.state.exists());
    }
}

fn corrupt_unrelated_metadata(fixture: &Fixture) {
    let store = fixture.store();
    let unrelated_path = fixture.root.path().join("unrelated-project");
    fs::create_dir(&unrelated_path).unwrap();
    let project = store
        .open_project(&unrelated_path.canonicalize().unwrap())
        .unwrap();
    let conversation = store
        .create_conversation(
            &ConversationScope::Project(project.id.clone()),
            "Unrelated Conversation",
            "unrelated-conversation",
        )
        .unwrap();
    let connection = Connection::open(fixture.state.join("hub.sqlite3")).unwrap();
    // Legacy TEXT affinity allows BLOB values without changing the schema or
    // violating its constraints. The typed metadata decoders must reject them.
    connection
        .execute(
            "UPDATE projects SET name=zeroblob(1) WHERE id=?1",
            [&project.id],
        )
        .unwrap();
    store
        .snapshot(&ConversationScope::Global)
        .expect_err("a global snapshot decodes the unrelated Project");
    connection
        .execute(
            "UPDATE conversations SET title=zeroblob(1) WHERE id=?1",
            params![conversation.id],
        )
        .unwrap();
    store
        .list_conversations(&ConversationScope::Global)
        .expect_err("a global conversation read decodes the unrelated Conversation");
}

fn assert_selected_intent(fixture: &Fixture, operation: &str, value: &Value) {
    let intent = match operation {
        "list-intents" => {
            assert_eq!(value["page"]["intents"].as_array().unwrap().len(), 1);
            &value["page"]["intents"][0]
        }
        "show-intent" => &value["intent"],
        "explain-intent" => &value["explanation"]["intent"],
        _ => panic!("expected a read operation"),
    };
    assert_eq!(intent["admission"]["intent_id"], fixture.intent_id);
}

fn assert_input_rejected(operation: &str, output: &Output) {
    assert_rejected(output);
    let diagnostic = String::from_utf8_lossy(&output.stderr);
    let prefix = match operation {
        "explain-intent" => "local intent explanation failed",
        "execute-intent" => "intent execution failed",
        _ => "local intent operation failed",
    };
    assert_eq!(
        diagnostic.trim(),
        format!("{prefix}: input_or_store_unavailable")
    );
}

fn at_project(fixture: &Fixture, operation: &str, project: &Path) -> Output {
    let mut arguments = vec!["--json", "-C", project.to_str().unwrap(), "run", operation];
    if operation != "list-intents" {
        arguments.push(&fixture.intent_id);
    }
    arguments.extend(["--owner", fixture.owner_path.to_str().unwrap()]);
    if matches!(operation, "prepare-intent" | "execute-intent") {
        arguments.extend(["--profile", fixture.profile_path.to_str().unwrap()]);
    }
    fixture.invoke(&arguments)
}
