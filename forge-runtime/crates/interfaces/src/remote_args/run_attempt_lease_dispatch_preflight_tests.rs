use crate::args::{Command, RemoteCommand, parse_tokens};

#[test]
fn remote_run_attempt_lease_dispatch_preflight_parses_bounded_input() {
    let parsed = parse_tokens(
        [
            "remote",
            "run-attempt-lease-dispatch-preflight-preview",
            "--input",
            "request.json",
        ]
        .map(str::to_owned),
    )
    .unwrap();
    assert_eq!(
        parsed.command,
        Command::Remote(RemoteCommand::RunAttemptLeaseDispatchPreflightPreview {
            input: "request.json".into(),
            instance_id: None,
            instance_view: None,
        })
    );
}

#[test]
fn remote_run_attempt_lease_dispatch_preflight_parses_instance_projection() {
    let parsed = parse_tokens(
        [
            "remote",
            "run-attempt-lease-dispatch-preflight-preview",
            "--input",
            "request.json",
            "--instance",
            "client-web-001",
            "--instance-view",
            "view.json",
        ]
        .map(str::to_owned),
    )
    .unwrap();
    assert_eq!(
        parsed.command,
        Command::Remote(RemoteCommand::RunAttemptLeaseDispatchPreflightPreview {
            input: "request.json".into(),
            instance_id: Some("client-web-001".into()),
            instance_view: Some("view.json".into()),
        })
    );
}

fn assert_rejected(tokens: &[&str]) {
    assert!(parse_tokens(tokens.iter().map(|token| (*token).to_owned())).is_err());
}

#[test]
fn remote_run_attempt_lease_dispatch_preflight_rejects_missing_or_duplicate_input() {
    assert_rejected(&["remote", "run-attempt-lease-dispatch-preflight-preview"]);
    assert_rejected(&[
        "remote",
        "run-attempt-lease-dispatch-preflight-preview",
        "--input",
        "a.json",
        "--input",
        "b.json",
    ]);
    assert_rejected(&[
        "remote",
        "run-attempt-lease-dispatch-preflight-preview",
        "--input",
        "request.json",
        "--instance-view",
        "view.json",
    ]);
    assert_rejected(&[
        "remote",
        "run-attempt-lease-dispatch-preflight-preview",
        "--input",
        "request.json",
        "--instance",
        "client-web-001",
        "--instance",
        "client-tui-001",
    ]);
    assert_rejected(&[
        "remote",
        "run-attempt-lease-dispatch-preflight-preview",
        "--input",
        " ",
    ]);
}
