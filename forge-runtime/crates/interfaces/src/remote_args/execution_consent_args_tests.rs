use super::*;

const DIGEST: &str = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";

fn grant_args() -> Vec<&'static str> {
    vec![
        "--idempotency-key",
        "consent-key-1",
        "remote",
        "execution-consent",
        "grant",
        "conversation-17",
        "--expected-project-id",
        "project-17",
        "--expected-profile-id",
        "profile-safe",
        "--expected-profile-sha256",
        DIGEST,
        "--expires-at-ms",
        "9007199254740991",
        "--confirm-execution-profile",
    ]
}

fn parse_grant(tokens: &[&str]) -> Result<crate::args::Args, String> {
    parse_tokens(tokens.iter().map(|token| (*token).to_owned()))
}

#[test]
fn execution_consent_grant_binds_explicit_preview_anchors() {
    let parsed = parse_grant(&grant_args()).unwrap();
    assert_eq!(parsed.idempotency_key.as_deref(), Some("consent-key-1"));
    assert_eq!(
        parsed.command,
        Command::Remote(RemoteCommand::ExecutionConsentGrant {
            conversation_id: "conversation-17".into(),
            expected_project_id: "project-17".into(),
            expected_profile_id: "profile-safe".into(),
            expected_profile_sha256: DIGEST.into(),
            expires_at_ms: 9_007_199_254_740_991,
            instance_id: None,
            instance_view: None,
        })
    );
}

#[test]
fn execution_consent_grant_accepts_a_paired_instance_projection() {
    let mut args = grant_args();
    args.extend([
        "--instance",
        "client-cli-001",
        "--instance-view",
        "view.json",
    ]);
    let parsed = parse_grant(&args).unwrap();
    let Command::Remote(RemoteCommand::ExecutionConsentGrant {
        instance_id,
        instance_view,
        ..
    }) = parsed.command
    else {
        panic!("expected execution-consent grant");
    };
    assert_eq!(instance_id.as_deref(), Some("client-cli-001"));
    assert_eq!(instance_view.as_deref(), Some("view.json"));
}

#[test]
fn execution_consent_revoke_is_an_exact_keyed_mutation() {
    let parsed = parse_grant(&[
        "--idempotency-key",
        "revoke-key-1",
        "remote",
        "execution-consent",
        "revoke",
        "grant-17",
    ])
    .unwrap();
    assert_eq!(parsed.idempotency_key.as_deref(), Some("revoke-key-1"));
    assert_eq!(
        parsed.command,
        Command::Remote(RemoteCommand::ExecutionConsentRevoke {
            grant_id: "grant-17".into(),
        })
    );
}

#[test]
fn execution_consent_grant_requires_every_anchor_and_confirmation() {
    for option in [
        "--expected-project-id",
        "--expected-profile-id",
        "--expected-profile-sha256",
        "--expires-at-ms",
        "--confirm-execution-profile",
    ] {
        let mut args = grant_args();
        let index = args.iter().position(|value| *value == option).unwrap();
        args.remove(index);
        if option != "--confirm-execution-profile" {
            args.remove(index);
        }
        assert!(parse_grant(&args).is_err(), "missing {option} was accepted");
    }
}

#[test]
fn execution_consent_grant_rejects_duplicate_and_unknown_options() {
    for duplicate in [
        vec!["--expected-project-id", "other-project"],
        vec!["--expected-profile-id", "other-profile"],
        vec!["--expected-profile-sha256", DIGEST],
        vec!["--expires-at-ms", "42"],
        vec!["--confirm-execution-profile"],
        vec![
            "--instance",
            "client-cli-001",
            "--instance",
            "client-cli-002",
        ],
        vec!["--instance-view", "one.json", "--instance-view", "two.json"],
    ] {
        let mut args = grant_args();
        args.extend(duplicate);
        assert!(parse_grant(&args).is_err());
    }
    let mut unknown = grant_args();
    unknown.push("--unknown");
    assert!(parse_grant(&unknown).is_err());
}

#[test]
fn execution_consent_grant_rejects_invalid_digest_expiry_and_projection() {
    for (option, value) in [
        (
            "--expected-profile-sha256",
            "Aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
        ),
        ("--expected-profile-sha256", "short"),
        ("--expires-at-ms", "0"),
        ("--expires-at-ms", "9007199254740992"),
        ("--expires-at-ms", "later"),
    ] {
        let mut args = grant_args();
        let index = args.iter().position(|item| *item == option).unwrap() + 1;
        args[index] = value;
        assert!(
            parse_grant(&args).is_err(),
            "invalid {option}={value} was accepted"
        );
    }
    let mut unpaired = grant_args();
    unpaired.extend(["--instance-view", "view.json"]);
    assert!(parse_grant(&unpaired).is_err());
}

#[test]
fn execution_consent_mutations_reject_invalid_identifiers_and_extra_arguments() {
    let mut invalid_project = grant_args();
    let index = invalid_project
        .iter()
        .position(|value| *value == "--expected-project-id")
        .unwrap()
        + 1;
    invalid_project[index] = "";
    assert!(parse_grant(&invalid_project).is_err());
    invalid_project[index] = "bad/project";
    assert!(parse_grant(&invalid_project).is_err());
    assert!(
        parse_grant(&[
            "--idempotency-key",
            "revoke-key-1",
            "remote",
            "execution-consent",
            "revoke",
            "grant-17",
            "--unexpected",
        ])
        .is_err()
    );
}
