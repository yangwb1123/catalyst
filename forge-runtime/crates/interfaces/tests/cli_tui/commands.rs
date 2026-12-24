use super::{
    LocalResponses, Screen,
    command_fixture::{ARGS, Fixture, Request, SCRIPT, invocation},
    final_stream,
};
use std::{fs, path::Path, process::Command};

fn open(f: &Fixture, req: &Request, dev: bool) -> Screen {
    let mut cli = Command::new(env!("CARGO_BIN_EXE_forge-runtime"));
    cli.env_clear()
        .env("PATH", std::env::var_os("PATH").unwrap())
        .env("HOME", f.root.path())
        .env("TERM", "xterm-256color")
        .env("TOKIO_WORKER_THREADS", "2")
        .current_dir(&f.project)
        .arg("--state-dir")
        .arg(&f.state)
        .arg("-C")
        .arg(&f.project)
        .arg("tui");
    if dev {
        cli.arg("--dev");
    }
    let mut screen = Screen::open(&mut cli);
    screen.wait_for("6 Commands");
    screen.send("6");
    screen.wait_for("Command inbox");
    screen.wait_for(&req.id);
    screen.wait_for("g Refresh · Enter to inspect");
    screen.send("\r");
    screen.wait_for(r#"program  "/bin/sh""#);
    screen.wait_for(r#"argv[0]  "-c""#);
    screen.wait_for(&format!("argv[1]  \"{SCRIPT}\""));
    screen.wait_for(&req.digest);
    screen
}

#[test]
fn a_separate_terminal_can_inspect_then_explicitly_approve_an_invocation() {
    let f = Fixture::new();
    let server = LocalResponses::start(vec![invocation(1), final_stream("done")]);
    let mut agent = f.spawn(&server, ARGS);
    let req = f.pending(&mut agent);
    let mut viewer = open(&f, &req, false);
    for key in ["a", "x"] {
        viewer.send(key);
        viewer.wait_for("Start tui --dev to decide a command");
    }
    viewer.close("q");
    let mut reviewer = open(&f, &req, true);
    reviewer.send("a");
    reviewer.wait_for("Approve command?");
    reviewer.wait_for(&req.id);
    reviewer.wait_for(&req.digest);
    reviewer.send("\x1b[200~y\x1b[201~");
    reviewer.wait_for("Cancelled · no action taken");
    assert!(!f.marker().exists());
    assert_eq!(f.show(&req)["status"], "pending");
    reviewer.send("a");
    reviewer.wait_for("Approve command?");
    reviewer.send("y");
    reviewer.wait_for("No commands waiting");
    reviewer.wait_for("Command approved");
    reviewer.close("q");
    agent.finish(0);
    assert_eq!(fs::read_to_string(f.marker()).unwrap(), "reviewed");
    assert_eq!(server.finish().len(), 2);
}

#[test]
fn original_project_can_reject_a_private_invocation_and_invalidate_a_stale_preview() {
    let f = Fixture::new();
    f.git();
    let server = LocalResponses::start(vec![invocation(1), final_stream("done")]);
    let mut agent = f.spawn(&server, &["--dev", "--review", "--approve-commands"]);
    let req = f.pending(&mut agent);
    let shown = f.show(&req);
    let work = Path::new(shown["workspace"].as_str().unwrap());
    assert_ne!(work, f.project.canonicalize().unwrap());
    let mut reviewer = open(&f, &req, true);
    let mut stale = open(&f, &req, true);
    stale.send("a");
    stale.wait_for("Approve command?");
    reviewer.send("x");
    reviewer.wait_for("Reject command?");
    reviewer.send("y");
    reviewer.wait_for("Command rejected");
    reviewer.close("q");
    agent.finish(0);
    stale.send("y");
    stale.wait_for("Refresh commands");
    stale.send("a");
    stale.wait_for("Open a command first");
    stale.send("g");
    stale.wait_for("No commands waiting");
    stale.close("q");
    assert_eq!(f.show(&req)["status"], "rejected");
    assert!(!f.marker().exists() && !work.join("marker.txt").exists());
    assert_eq!(server.finish().len(), 2);
}
