use super::IntentQueueCommand;
use super::{Command, RunCommand, parse_tokens};

#[test]
fn local_intent_commands_parse_explicit_files() {
    let args = parse_tokens(["run", "intent-profile", "profile.json"].map(str::to_owned))
        .expect("profile inspection");
    assert_eq!(
        args.command,
        Command::Run(RunCommand::IntentProfile {
            profile: "profile.json".into(),
        })
    );
    let args = parse_tokens(
        [
            "-C",
            "/srv/project",
            "run",
            "prepare-intent",
            "intent-1",
            "--profile",
            "profile.json",
            "--owner",
            "owner.json",
        ]
        .map(str::to_owned),
    )
    .expect("explicit preparation");
    assert_eq!(
        args.command,
        Command::Run(RunCommand::PrepareIntent {
            intent_id: "intent-1".into(),
            owner: "owner.json".into(),
            profile: "profile.json".into(),
        })
    );
}

#[test]
fn local_intent_preparation_rejects_missing_or_ambiguous_controls() {
    for command in [
        "run prepare-intent i --owner o --profile p",
        "-C /p run prepare-intent i --owner o",
        "-C /p run prepare-intent i --profile p",
        "-C /p run prepare-intent i --owner o --owner o --profile p",
        "-C /p run prepare-intent i --owner o --profile p --execute",
        "-C /p --idempotency-key k run prepare-intent i --owner o --profile p",
    ] {
        assert!(parse_tokens(command.split_whitespace().map(str::to_owned)).is_err());
    }
}

#[test]
fn profile_inspection_rejects_ignored_scope_and_mutation_flags() {
    for tokens in [
        vec!["-C", "/p", "run", "intent-profile", "p"],
        vec!["--group", "g", "run", "intent-profile", "p"],
        vec!["--idempotency-key", "k", "run", "intent-profile", "p"],
        vec!["run", "intent-profile", "p", "unexpected"],
    ] {
        assert!(parse_tokens(tokens.into_iter().map(str::to_owned)).is_err());
    }
}

#[test]
fn queue_commands_require_exact_scope_owner_and_bounded_pagination() {
    for command in [
        "run list-intents --owner o",
        "--group g run list-intents --owner o",
        "-C /p run list-intents",
        "-C /p run list-intents --owner o --limit 0",
        "-C /p run list-intents --owner o --limit 26",
        "-C /p run list-intents --owner o --before 1",
        "-C /p run list-intents --owner o --before -1:i",
        "-C /p run list-intents --owner o --before 18446744073709551615:i",
        "-C /p run show-intent i --owner o --limit 1",
        "-C /p run cancel-intent i --owner o --owner o",
        "-C /p run cancel-intent i --owner o --execute",
        "-C /p --idempotency-key k run cancel-intent i --owner o",
    ] {
        assert!(
            parse_tokens(command.split_whitespace().map(str::to_owned)).is_err(),
            "{command}"
        );
    }
}

#[test]
fn queue_parser_preserves_cursor_and_exact_intent_selection() {
    let parsed = parse_tokens(
        "-C /p run list-intents --owner o --limit 2 --before 17:i:x"
            .split_whitespace()
            .map(str::to_owned),
    )
    .unwrap();
    let Command::Run(RunCommand::IntentQueue(IntentQueueCommand::List {
        limit,
        before: Some(cursor),
        ..
    })) = parsed.command
    else {
        panic!("list")
    };
    assert_eq!(limit, 2);
    assert_eq!(cursor.submitted_at_ms, 17);
    assert_eq!(cursor.intent_id, "i:x");
    for operation in ["show-intent", "explain-intent", "cancel-intent"] {
        let command = format!("-C /p run {operation} i --owner o");
        assert!(parse_tokens(command.split_whitespace().map(str::to_owned)).is_ok());
    }
}

#[test]
fn explain_intent_requires_exact_read_only_selection() {
    let command = "-C /p run explain-intent i --owner o";
    let parsed = parse_tokens(command.split_whitespace().map(str::to_owned)).unwrap();
    assert_eq!(
        parsed.command,
        Command::Run(RunCommand::IntentQueue(IntentQueueCommand::Explain {
            intent_id: "i".into(),
            owner: "o".into()
        }))
    );
    for command in [
        "run explain-intent i --owner o",
        "--group g run explain-intent i --owner o",
        "-C /p run explain-intent i",
        "-C /p run explain-intent --owner o",
        "-C /p run explain-intent i --owner o --owner o",
        "-C /p run explain-intent i --owner o --profile p",
        "-C /p run explain-intent i --owner o --limit 1",
        "-C /p run explain-intent i --owner o --before 1:i",
        "-C /p run explain-intent i --owner o --execute",
        "-C /p run explain-intent i --owner o --retry",
        "-C /p --idempotency-key k run explain-intent i --owner o",
    ] {
        assert!(
            parse_tokens(command.split_whitespace().map(str::to_owned)).is_err(),
            "{command}"
        );
    }
}

#[test]
fn execute_intent_requires_one_exact_local_selection() {
    let command = "-C /p run execute-intent i --owner o --profile p";
    let parsed = parse_tokens(command.split_whitespace().map(str::to_owned)).unwrap();
    assert_eq!(
        parsed.command,
        Command::Run(RunCommand::ExecuteIntent {
            intent_id: "i".into(),
            owner: "o".into(),
            profile: "p".into(),
        })
    );
    for command in [
        "run execute-intent i --owner o --profile p",
        "--group g run execute-intent i --owner o --profile p",
        "-C /p run execute-intent i --owner o",
        "-C /p run execute-intent i --profile p",
        "-C /p run execute-intent i --owner o --owner o --profile p",
        "-C /p run execute-intent i --owner o --profile p --profile p",
        "-C /p run execute-intent i --owner o --profile p --retry",
        "-C /p run execute-intent i --owner o --profile p --live",
        "-C /p --idempotency-key k run execute-intent i --owner o --profile p",
    ] {
        assert!(
            parse_tokens(command.split_whitespace().map(str::to_owned)).is_err(),
            "{command}"
        );
    }
}
