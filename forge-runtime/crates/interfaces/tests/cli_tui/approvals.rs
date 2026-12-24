use super::{Fixture, Screen};
use std::{fs, path::Path};

fn proposal(f: &Fixture, contents: &[u8]) -> (String, String) {
    let cp = f.query(&["changes", "start"]);
    let work = Path::new(cp["workspace"].as_str().unwrap());
    fs::write(work.join("note.txt"), contents).unwrap();
    let id = cp["checkpoint_id"].as_str().unwrap();
    let review = f.query(&["changes", "show", id]);
    (id.into(), review["patch_sha256"].as_str().unwrap().into())
}

fn inbox(f: &Fixture, dev: bool) -> Screen {
    let mut cli = f.cli();
    cli.arg("tui");
    if dev {
        cli.arg("--dev");
    }
    let mut screen = Screen::open(&mut cli);
    screen.send("5");
    screen.wait_for("Approval inbox");
    screen.wait_for("g Refresh · 3 Reviews");
    screen.send("\r");
    screen
}

#[test]
fn one_terminal_requests_and_a_new_terminal_explicitly_approves_the_patch() {
    let f = Fixture::with_git();
    let (id, sha) = proposal(&f, b"new proposal\n");
    let mut author = Screen::open(f.cli().args(["tui", "--dev"]));
    author.send("3");
    author.wait_for("pending");
    author.send("\r");
    author.wait_for("new proposal");
    author.send("p");
    author.wait_for("Request approval?");
    author.send("n");
    author.wait_for("Cancelled · no action taken");
    assert_eq!(f.query(&["changes", "show", &id])["status"], "pending");
    author.send("p");
    author.wait_for("Request approval?");
    author.send("y");
    author.wait_for("Approval requested");
    author.close("q");

    let mut reviewer = inbox(&f, true);
    reviewer.wait_for("new proposal");
    reviewer.send("a");
    reviewer.wait_for("Approve and apply?");
    reviewer.send("\x1b[200~y\x1b[201~");
    reviewer.wait_for("Cancelled · no action taken");
    assert_eq!(f.note(), "original text\n");
    let row = f.query(&["approvals", "show", &id]);
    assert_eq!(row["status"], "awaiting_approval");
    assert_eq!(row["patch_sha256"], sha);
    reviewer.send("a");
    reviewer.wait_for("Approve and apply?");
    reviewer.send("y");
    reviewer.wait_for("No approvals waiting");
    reviewer.wait_for("Approved and applied");
    reviewer.close("q");
    assert_eq!(f.note(), "new proposal\n");
    assert_eq!(f.query(&["approvals", "show", &id])["status"], "applied");
}

#[test]
fn a_cli_request_can_be_reviewed_read_only_then_rejected_in_a_dev_terminal() {
    let f = Fixture::with_git();
    let (id, sha) = proposal(&f, b"declined edit\n");
    f.query(&["approvals", "request", &id, "--confirm", &sha]);
    let mut viewer = inbox(&f, false);
    viewer.wait_for("declined edit");
    for key in ["a", "x"] {
        viewer.send(key);
        viewer.wait_for("Start tui --dev");
    }
    viewer.close("q");
    let mut reviewer = inbox(&f, true);
    reviewer.wait_for("declined edit");
    reviewer.send("x");
    reviewer.wait_for("Reject patch?");
    reviewer.send("n");
    reviewer.wait_for("Cancelled · no action taken");
    assert_eq!(
        f.query(&["approvals", "show", &id])["status"],
        "awaiting_approval"
    );
    reviewer.send("x");
    reviewer.wait_for("Reject patch?");
    reviewer.send("y");
    reviewer.wait_for("Rejected");
    reviewer.close("q");
    assert_eq!(f.note(), "original text\n");
    assert_eq!(f.query(&["approvals", "show", &id])["status"], "rejected");
}

#[test]
fn an_incomplete_binary_preview_cannot_authorize_an_approval_decision() {
    let f = Fixture::with_git();
    let (id, sha) = proposal(&f, b"\0binary\n");
    f.query(&["approvals", "request", &id, "--confirm", &sha]);
    let mut reviewer = inbox(&f, true);
    reviewer.wait_for("Partial preview");
    for key in ["a", "x"] {
        reviewer.send(key);
        reviewer.wait_for("Incomplete preview");
    }
    reviewer.close("q");
    assert_eq!(f.note(), "original text\n");
    assert_eq!(
        f.query(&["approvals", "show", &id])["status"],
        "awaiting_approval"
    );
}

#[cfg(target_os = "linux")]
#[test]
fn replacing_the_installation_does_not_change_the_binary_deciding_a_reviewed_patch() {
    let f = Fixture::with_git();
    let (id, sha) = proposal(&f, b"approved after upgrade\n");
    f.query(&["approvals", "request", &id, "--confirm", &sha]);
    let dir = tempfile::TempDir::new().unwrap();
    let installed = dir.path().join("forge-runtime");
    let executable = env!("CARGO_BIN_EXE_forge-runtime");
    if fs::hard_link(executable, &installed).is_err() {
        fs::copy(executable, &installed).unwrap();
    }
    let mut cmd = f.isolated(installed.to_str().unwrap());
    cmd.arg("--state-dir")
        .arg(f.state.path())
        .arg("-C")
        .arg(f.project.path())
        .args(["tui", "--dev"]);
    let mut screen = Screen::open(&mut cmd);
    screen.send("5");
    screen.wait_for("g Refresh · 3 Reviews");
    screen.send("\r");
    screen.wait_for("approved after upgrade");
    screen.send("a");
    screen.wait_for("Approve and apply?");
    fs::remove_file(installed).unwrap();
    screen.send("y");
    screen.wait_for("Approved and applied");
    screen.close("q");
    assert_eq!(f.note(), "approved after upgrade\n");
}

#[test]
fn retargeting_a_project_alias_cannot_switch_the_open_terminal_to_another_inbox() {
    let original = Fixture::with_git();
    let other = Fixture::with_git();
    let (id, sha) = proposal(&original, b"only original project\n");
    original.query(&["approvals", "request", &id, "--confirm", &sha]);
    let directory = tempfile::TempDir::new().unwrap();
    let alias = directory.path().join("project");
    std::os::unix::fs::symlink(original.project.path(), &alias).unwrap();
    let mut cli = original.isolated(env!("CARGO_BIN_EXE_forge-runtime"));
    cli.arg("--state-dir")
        .arg(original.state.path())
        .arg("-C")
        .arg(&alias)
        .args(["tui", "--dev"]);
    let mut screen = Screen::open(&mut cli);
    screen.wait_for(
        original
            .project
            .path()
            .file_name()
            .unwrap()
            .to_str()
            .unwrap(),
    );
    fs::remove_file(&alias).unwrap();
    std::os::unix::fs::symlink(other.project.path(), &alias).unwrap();
    screen.send("5");
    screen.wait_for(&id);
    screen.wait_for("g Refresh · 3 Reviews");
    screen.send("\r");
    screen.wait_for("only original project");
    screen.send("a");
    screen.wait_for("Approve and apply?");
    screen.send("y");
    screen.wait_for("Approved and applied");
    screen.close("q");
    assert_eq!(original.note(), "only original project\n");
    assert_eq!(other.note(), "original text\n");
}

#[test]
fn replacing_the_canonical_directory_blocks_a_confirmed_decision() {
    let f = Fixture::with_git();
    let (id, sha) = proposal(&f, b"do not apply\n");
    f.query(&["approvals", "request", &id, "--confirm", &sha]);
    let mut screen = inbox(&f, true);
    screen.wait_for("do not apply");
    screen.send("a");
    screen.wait_for("Approve and apply?");
    let holder = tempfile::TempDir::new().unwrap();
    let saved = holder.path().join("original");
    fs::rename(f.project.path(), &saved).unwrap();
    fs::create_dir(f.project.path()).unwrap();
    screen.send("y");
    screen.wait_for("Project changed or unavailable · reopen tui");
    screen.close("q");
    assert!(!f.project.path().join("note.txt").exists());
    fs::remove_dir(f.project.path()).unwrap();
    fs::rename(saved, f.project.path()).unwrap();
    assert_eq!(f.note(), "original text\n");
    assert_eq!(
        f.query(&["approvals", "show", &id])["status"],
        "awaiting_approval"
    );
}
