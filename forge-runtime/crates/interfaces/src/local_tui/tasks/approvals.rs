use super::{Action, App, Journal, Page, Task, approval_receipt};
use crate::{
    args::{Args, Command, TuiOptions},
    local_tui::{Reviews, board::Board, history::History, terminal::Key},
};
use serde_json::{Value, json};

const ID: &str = "cp-00000000000000000000000000000001";

fn args() -> Args {
    Args {
        state_dir: None,
        project: None,
        group: None,
        idempotency_key: None,
        json: false,
        command: Command::Hub,
    }
}

fn row() -> Value {
    json!({
        "type": "approval",
        "checkpoint_id": ID,
        "status": "awaiting_approval",
        "patch_sha256": "a".repeat(64),
        "patch": "+one change\n",
        "acceptance": "not_run"
    })
}

fn inbox<'a>(args: &'a Args, options: &'a TuiOptions) -> App<'a> {
    let mut app = App {
        args,
        options,
        project: crate::local_tui::CapStdAgentWorkspace::open_selected(std::path::Path::new("."))
            .unwrap(),
        page: Page::Approvals,
        history: History::default(),
        board: Board::default(),
        journal: Journal::default(),
        reviews: Reviews::default(),
        commands: crate::local_tui::commands::Inbox::default(),
        editor: None,
        confirm: None,
        active: None,
        following: None,
        status: String::new(),
        scroll: 0,
        scroll_max: 0,
        help: false,
    };
    let mut list = json!({"type":"approval_list","checkpoints":[row()],"truncated":false});
    app.install_list(&mut list).unwrap();
    app
}

#[test]
fn no_inbox_shortcut_can_submit_a_prompt_or_decide_an_unopened_patch() {
    let args = args();
    let options = TuiOptions {
        dev: true,
        ..TuiOptions::default()
    };
    let mut app = inbox(&args, &options);
    app.journal.resume = Some("stale".into());
    for key in "nirevxuadp".chars() {
        app.key(Key::Char(key), false).unwrap();
        assert!(app.active.is_none() && app.confirm.is_none() && app.editor.is_none());
    }
    app.finish_patch(Task::Preview, row()).unwrap();
    for key in ['u', 'd', 'p'] {
        assert!(app.key(Key::Char(key), false).is_err());
        assert!(app.confirm.is_none());
    }
}

#[test]
fn confirmation_keeps_full_id_and_digest_on_a_narrow_screen() {
    let args = args();
    let options = TuiOptions {
        dev: true,
        ..TuiOptions::default()
    };
    let mut app = inbox(&args, &options);
    app.finish_patch(Task::Preview, row()).unwrap();
    app.key(Key::Char('a'), false).unwrap();
    assert!(app.confirm == Some(Action::Approve));
    let frame = app.frame((64, 16), false);
    assert_eq!(frame.lines().count(), 16);
    assert!(frame.contains("5 Approvals") && frame.contains("Approve and apply?"));
    assert!(frame.contains(ID) && frame.contains(&"a".repeat(64)));
    app.key(Key::Down, false).unwrap();
    assert!(app.confirm.is_none());
    app.key(Key::Char('x'), false).unwrap();
    assert!(app.confirm == Some(Action::Reject));
    app.reviews.entries.clear();
    assert!(app.key(Key::Char('y'), false).is_err());
    assert!(app.active.is_none());
}

#[test]
fn changed_approval_requires_refresh_and_a_fresh_preview() {
    let args = args();
    let options = TuiOptions::default();
    for (key, value) in [
        ("patch_sha256", "b".repeat(64)),
        ("status", "rejected".into()),
    ] {
        let mut app = inbox(&args, &options);
        let mut changed = row();
        changed[key] = value.into();
        assert!(app.finish_patch(Task::Preview, changed).is_err());
        assert!(app.reviews.patch.is_none());
        assert!(app.preview().is_err());
        assert!(app.active.is_none());
    }
}

#[test]
fn an_incomplete_or_busy_inbox_never_reports_no_waiting_approvals() {
    let args = args();
    let options = TuiOptions::default();
    let mut app = inbox(&args, &options);
    for rows in [json!([]), json!([{"checkpoint_id":ID, "status":"busy"}])] {
        let mut data = json!({"type":"approval_list","checkpoints":rows,"truncated":true});
        app.install_list(&mut data).unwrap();
        let frame = app.frame((64, 16), false);
        assert!(frame.contains("partial list") && !frame.contains("No approvals waiting"));
        assert!(app.preview().is_err());
    }
}

#[test]
fn receipt_replay_is_distinct_from_a_new_write() {
    let mut receipt = json!({"type":"approval","status":"applied","replayed":true});
    assert_eq!(
        approval_receipt(Action::Approve, &receipt),
        Ok("Already approved and applied")
    );
    receipt["replayed"] = false.into();
    assert!(approval_receipt(Action::Reject, &receipt).is_err());
    receipt["status"] = "applying".into();
    assert!(approval_receipt(Action::Approve, &receipt).is_err());
}
