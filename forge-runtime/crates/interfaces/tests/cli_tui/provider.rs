//! Resuming an existing journal must not send today's key to an endpoint
//! recorded by a different configuration. All endpoints here are loopback.
use super::*;

const MODEL: &str = "offline-test-model";
const DUMMY_KEY: &str = "dummy-offline-key";

fn interrupted_at(endpoint: &str) -> Fixture {
    incomplete(
        RunProvider::OpenAiResponses {
            endpoint: endpoint.to_owned(),
            model: MODEL.into(),
        },
        true,
    )
}

fn expect_tui_refusal(fixture: &Fixture, endpoint: &str, model: &str, reason: &str) {
    let mut screen = Screen::open(
        fixture
            .cli()
            .env("OPENAI_BASE_URL", endpoint)
            .env("OPENAI_API_KEY", DUMMY_KEY)
            .args(["tui", "--model", model]),
    );
    screen.wait_for("Blocked");
    screen.wait_for(reason);
    screen.send("r");
    screen.wait_for("! ");
    screen.close("q");
}

fn expect_cli_refusal(fixture: &Fixture, endpoint: &str, with_key: bool) {
    let mut command = fixture.cli();
    command.env("OPENAI_BASE_URL", endpoint);
    if with_key {
        command.env("OPENAI_API_KEY", DUMMY_KEY);
    }
    let output = command
        .args(["run", "resume", "incomplete-run"])
        .output()
        .unwrap();
    let error = String::from_utf8_lossy(&output.stderr);
    assert!(!output.status.success());
    assert!(output.stdout.is_empty());
    assert!(error.contains("provider endpoint changed"), "{error}");
    assert!(!error.contains(DUMMY_KEY));
    assert!(!error.contains("OPENAI_API_KEY is required"));
}

#[test]
fn endpoint_drift_refuses_tui_and_cli_resume_before_looking_up_the_current_key() {
    let (recorded, first_gate) = LocalResponses::start_gated(final_stream("Never sent"));
    let (current, second_gate) = LocalResponses::start_gated(final_stream("Never sent"));
    let fixture = interrupted_at(recorded.endpoint());
    expect_tui_refusal(
        &fixture,
        current.endpoint(),
        MODEL,
        "provider endpoint changed",
    );
    expect_cli_refusal(&fixture, current.endpoint(), false);
    expect_cli_refusal(&fixture, current.endpoint(), true);
    drop((first_gate, second_gate));
    assert!(recorded.finish().is_empty());
    assert!(current.finish().is_empty());
}

#[test]
fn explicit_model_drift_refuses_resume_even_when_the_endpoint_matches() {
    let (server, gate) = LocalResponses::start_gated(final_stream("Never sent"));
    let fixture = interrupted_at(server.endpoint());
    expect_tui_refusal(
        &fixture,
        server.endpoint(),
        "other-model",
        "model selection changed",
    );
    drop(gate);
    assert!(server.finish().is_empty());
}

#[test]
fn matching_endpoint_and_model_allow_one_explicit_continuation() {
    let server = LocalResponses::start(vec![final_stream("Resumed by operator")]);
    let fixture = interrupted_at(server.endpoint());
    let mut screen = Screen::open(
        fixture
            .cli()
            .env("OPENAI_BASE_URL", server.endpoint())
            .env("OPENAI_API_KEY", DUMMY_KEY)
            .args(["tui", "--model", MODEL]),
    );
    screen.wait_for("Incomplete");
    screen.send("r");
    screen.wait_for("Resume run?");
    screen.send("y");
    screen.wait_for("Resumed by operator");
    screen.wait_for("Run completed");
    screen.close("q");
    let requests = server.finish();
    assert_eq!(requests.len(), 1);
    assert_eq!(requests[0]["model"], MODEL);
}

#[test]
fn checkpoint_cannot_display_a_run_from_another_working_copy() {
    let fixture = Fixture::with_git();
    let server = LocalResponses::start(vec![final_stream("Private response")]);
    let mut screen = Screen::open(fixture.agent(&server).arg("--dev"));
    screen.send("e");
    screen.wait_for("Edit · private copy");
    screen.send("Review the note\r");
    screen.wait_for("Review ready");
    screen.close("q");
    assert_eq!(server.finish().len(), 1);
    let original = fixture.query(&["changes", "list"]);
    let first = &original["checkpoints"][0];
    let mut viewer = Screen::open(fixture.cli().arg("tui"));
    viewer.send("3");
    viewer.wait_for("pending");
    viewer.send("v");
    viewer.wait_for("Private response");
    viewer.close("q");
    let other = fixture.query(&["changes", "start"]);
    let path = Path::new(other["workspace"].as_str().unwrap())
        .parent()
        .unwrap()
        .join("record.json");
    let mut record: Value = serde_json::from_slice(&fs::read(&path).unwrap()).unwrap();
    record["run_id"] = first["run_id"].clone();
    fs::write(path, serde_json::to_vec(&record).unwrap()).unwrap();
    let mut wrong = Screen::open(fixture.cli().arg("tui"));
    wrong.send("3");
    wrong.wait_for(other["checkpoint_id"].as_str().unwrap());
    wrong.send("v");
    wrong.wait_for("Cannot read local Hub");
    wrong.close("q");
}
