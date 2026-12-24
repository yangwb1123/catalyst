use super::{Action, App, Inbox, Key, Page, Task};
use crate::{
    args::{Args, Command, TuiOptions},
    local_tui::{Journal, Reviews, board::Board, history::History, text::width},
};
use forge_runtime_infrastructure::CapStdAgentWorkspace;
use serde_json::{Value, json};
use std::path::Path;

const ID: &str = "cmd-00000000000000000000000000000001";

fn args() -> Args {
    Args {
        state_dir: None,
        project: None,
        command: Command::Hub,
        group: None,
        json: false,
        idempotency_key: None,
    }
}

fn request() -> Value {
    json!({
        "type": "command_approval", "command_id": ID, "command_sha256": "a".repeat(64),
        "run_id": "review-run", "tool_started_sequence": 13, "created_at_ms": 1,
        "expires_at_ms": u64::MAX, "status": "pending", "program": "/bin/tool",
        "argv": ["", "  ", "hello world", "\u{1b}[2J\r\n\u{202e}", "\\u001b", "🚀"],
        "cwd": ".", "workspace": "/a b", "timeout_ms": 1000, "tool_call_id": "call_1",
    })
}

fn app<'a>(args: &'a Args, options: &'a TuiOptions) -> App<'a> {
    let mut commands = Inbox::default();
    let mut other = request();
    other["command_id"] = "cmd-00000000000000000000000000000002".into();
    commands
        .install(json!({"type":"command_list", "commands":[request(), other], "truncated":false}))
        .unwrap();
    App {
        args,
        options,
        project: CapStdAgentWorkspace::open_selected(Path::new(".")).unwrap(),
        page: Page::Commands,
        history: History::default(),
        board: Board::default(),
        journal: Journal::default(),
        reviews: Reviews::default(),
        commands,
        editor: None,
        confirm: None,
        active: None,
        following: None,
        status: String::new(),
        scroll: 0,
        scroll_max: 0,
        help: false,
    }
}

fn dev() -> TuiOptions {
    TuiOptions {
        dev: true,
        ..TuiOptions::default()
    }
}

#[test]
fn preview_uses_lossless_ascii_json_and_distinguishes_backslashes_from_controls() {
    let (args, options) = (args(), TuiOptions::default());
    let mut app = app(&args, &options);
    app.finish_command(Task::PreviewCommand, Some(0), None, Some(request()))
        .unwrap();
    let frame = app.frame((120, 32), false);
    for expected in [
        r#"program  "/bin/tool""#,
        r#"argv[0]  """#,
        r#"argv[1]  "  ""#,
        r#"argv[2]  "hello world""#,
        r#"argv[3]  "\u001b[2J\r\n\u202e""#,
        r#"argv[4]  "\\u001b""#,
        r#"argv[5]  "\ud83d\ude80""#,
        r#"cwd      ".""#,
        r#"workspace  "/a b""#,
        "timeout_ms  1000",
        "review-run",
        "call_1",
    ] {
        assert!(frame.contains(expected), "missing {expected} in {frame}");
    }
    for key in ['a', 'x'] {
        assert!(app.key(Key::Char(key), false).is_err());
        assert!(app.confirm.is_none() && app.active.is_none());
    }
}

#[test]
fn minimum_size_supports_scrolling_and_confirmation_without_retargeting() {
    let (args, options) = (args(), dev());
    let mut app = app(&args, &options);
    let mut value = request();
    value["argv"] = json!(["a".repeat(2000), "last argument"]);
    app.finish_command(Task::PreviewCommand, Some(0), None, Some(value))
        .unwrap();
    let frame = app.frame((64, 16), false);
    assert!(frame.contains("6 Commands") && frame.contains('↪') && frame.contains("  │a"));
    assert_eq!(frame.lines().count(), 16);
    app.key(Key::Down, false).unwrap();
    assert_eq!((app.commands.index, app.scroll), (0, 1));
    app.key(Key::End, false).unwrap();
    let frame = app.frame((64, 16), false);
    assert!(frame.contains(ID) && !frame.contains("program  "));
    app.key(Key::Char('a'), false).unwrap();
    assert!(app.confirm == Some(Action::ApproveCommand));
    let frame = app.frame((64, 16), false);
    assert_eq!(frame.lines().count(), 16);
    assert!(frame.contains("Approve command?") && frame.contains(ID));
    assert!(frame.contains(&"a".repeat(64)));
    app.key(Key::Down, false).unwrap();
    assert!(app.confirm.is_none() && app.commands.index == 0);
    app.key(Key::Char('x'), false).unwrap();
    assert!(app.confirm == Some(Action::RejectCommand));
    app.commands.index = 1;
    assert!(app.key(Key::Char('y'), false).is_err());
    assert!(app.active.is_none() && app.confirm.is_none());
}

#[test]
fn unknown_or_incomplete_command_cannot_be_confirmed() {
    let (args, options) = (args(), dev());
    for (key, value) in [
        ("status", json!("approved")),
        ("command_sha256", json!("b".repeat(64))),
        ("command_id", json!("-C")),
        ("run_id", json!("foreign")),
        ("tool_started_sequence", json!(14)),
        ("expires_at_ms", json!(2)),
        ("truncated", json!(true)),
        ("argv", json!([null])),
        ("argv", json!(["x".repeat(1024 * 1024)])),
        ("timeout_ms", Value::Null),
    ] {
        let mut app = app(&args, &options);
        let mut changed = request();
        changed[key] = value;
        assert!(
            app.finish_command(Task::PreviewCommand, Some(0), None, Some(changed))
                .is_err()
        );
        assert!(app.commands.preview.is_none() && !app.commands.loaded);
        assert!(app.key(Key::Char('a'), false).is_err());
        assert!(app.confirm.is_none() && app.active.is_none());
    }
}

#[test]
fn only_an_open_request_in_the_current_project_can_be_decided() {
    let (args, options) = (args(), dev());
    let mut app = app(&args, &options);
    app.journal.resume = Some("stale".into());
    for key in "nirevxuadp".chars() {
        let _ = app.key(Key::Char(key), false);
        assert!(app.confirm.is_none() && app.active.is_none() && app.editor.is_none());
    }
    app.finish_command(Task::PreviewCommand, Some(0), None, Some(request()))
        .unwrap();
    app.key(Key::Esc, false).unwrap();
    assert!(app.key(Key::Char('a'), false).is_err());
    app.finish_command(Task::PreviewCommand, Some(0), None, Some(request()))
        .unwrap();
    app.key(Key::Char('x'), false).unwrap();
    app.commands.entries[0].expires_at_ms = 10;
    assert!(app.key(Key::Char('y'), false).is_err());
    assert!(app.confirm.is_none() && app.active.is_none());
}

#[test]
fn failed_decision_or_partial_list_does_not_signal_an_empty_inbox() {
    let (args, options) = (args(), dev());
    let mut app = app(&args, &options);
    app.finish_command(Task::PreviewCommand, Some(0), None, Some(request()))
        .unwrap();
    app.finish_command(
        Task::Decide(Action::RejectCommand),
        Some(1),
        Some("stale"),
        None,
    )
    .unwrap();
    assert!(!app.commands.loaded && app.commands.preview.is_none());
    assert!(app.frame((64, 16), false).contains("Refresh commands"));
    let list = json!({"type":"command_list", "commands":[], "truncated":true});
    app.finish_command(Task::ListCommands(None), Some(0), None, Some(list))
        .unwrap();
    let frame = app.frame((64, 16), false);
    assert!(frame.contains("partial list") && !frame.contains("No commands waiting"));
    let (_, details) = app.commands.details(41);
    assert!(details.iter().all(|row| width(row) <= 41));
}

#[test]
fn decision_receipt_must_match_the_selected_invocation() {
    let (args, options) = (args(), dev());
    let mut app = app(&args, &options);
    app.finish_command(Task::PreviewCommand, Some(0), None, Some(request()))
        .unwrap();
    let view = app.commands.preview.as_ref().unwrap();
    let mut response = request();
    response["type"] = json!("command_decision");
    response["status"] = json!("approved");
    response["replayed"] = true.into();
    assert_eq!(
        view.receipt(Action::ApproveCommand, &response),
        Ok("Command already approved")
    );
    assert!(view.receipt(Action::RejectCommand, &response).is_err());
    response["command_sha256"] = json!("b".repeat(64));
    assert!(view.receipt(Action::ApproveCommand, &response).is_err());
}
