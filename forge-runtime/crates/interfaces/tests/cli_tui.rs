#![cfg(unix)]

#[path = "cli_tui/approvals.rs"]
mod approvals;
#[path = "cli_command_approvals/fixture.rs"]
#[allow(dead_code)]
mod command_fixture;
#[path = "cli_tui/commands.rs"]
mod commands;
#[path = "cli_agent_e2e_support/mod.rs"]
#[allow(dead_code)]
mod e2e_support;
#[path = "cli_tui/follow.rs"]
mod follow;
#[path = "cli_tui/provider.rs"]
mod provider;
#[path = "cli_tui/review.rs"]
mod review;
#[allow(dead_code)]
mod support;
#[path = "cli_tui/task_center.rs"]
mod task_center;

use std::{
    fs::{self, File},
    io::{ErrorKind, Read, Write},
    path::Path,
    process::{Child, Command},
    thread,
    time::{Duration, Instant},
};

use e2e_support::{LocalResponses, final_stream, tool_stream};
use forge_runtime_domain::RunProvider;
use nix::{
    fcntl::{FcntlArg, FdFlag, OFlag, fcntl},
    pty::{Winsize, openpty},
    sys::termios::{LocalFlags, Termios, tcgetattr},
};
use serde_json::{Value, json};
use tempfile::TempDir;

const TIMEOUT: Duration = Duration::from_secs(20);
const ENTER: &str = "\x1b[?1049h";
const LEAVE: &str = "\x1b[?1049l";

struct Fixture {
    state: TempDir,
    project: TempDir,
}

impl Fixture {
    fn new() -> Self {
        let state = TempDir::new().unwrap();
        let project = TempDir::new().unwrap();
        fs::write(project.path().join("note.txt"), "original text\n").unwrap();
        Self { state, project }
    }

    fn isolated(&self, program: &str) -> Command {
        let mut command = Command::new(program);
        command
            .env_clear()
            .env("PATH", std::env::var_os("PATH").unwrap())
            .env("HOME", self.state.path())
            .env("TERM", "xterm-256color")
            .env("TOKIO_WORKER_THREADS", "2")
            .env("GIT_CONFIG_NOSYSTEM", "1")
            .current_dir(self.project.path());
        command
    }

    fn cli(&self) -> Command {
        let mut command = self.isolated(env!("CARGO_BIN_EXE_forge-runtime"));
        command
            .arg("--state-dir")
            .arg(self.state.path())
            .arg("-C")
            .arg(self.project.path());
        command
    }

    fn query(&self, args: &[&str]) -> Value {
        let out = self.cli().arg("--json").args(args).output().unwrap();
        assert!(out.status.success(), "{out:?}");
        serde_json::from_slice(&out.stdout).unwrap()
    }

    fn git(&self, args: &[&str]) {
        let out = self.isolated("git").args(args).output().unwrap();
        assert!(out.status.success(), "{out:?}");
    }

    fn with_git() -> Self {
        let fixture = Self::new();
        fixture.git(&["init", "--quiet", "--template="]);
        fixture.git(&["add", "note.txt"]);
        fixture
    }

    fn agent(&self, server: &LocalResponses) -> Command {
        let mut command = self.cli();
        command
            .env("OPENAI_API_KEY", "dummy-offline-key")
            .env("OPENAI_BASE_URL", server.endpoint())
            .args(["tui", "--model", "offline-test-model"]);
        command
    }

    fn note(&self) -> String {
        fs::read_to_string(self.project.path().join("note.txt")).unwrap()
    }
}

// Retain the slave to check terminal flags after shutdown. Read until the
// expected frame and keep any trailing bytes for the next assertion.
struct Screen {
    master: File,
    slave: File,
    saved: Termios,
    child: Child,
    unread: Vec<u8>,
}

impl Screen {
    fn open(command: &mut Command) -> Self {
        let size = Winsize {
            ws_row: 32,
            ws_col: 118,
            ws_xpixel: 0,
            ws_ypixel: 0,
        };
        let pair = openpty(Some(&size), None).unwrap();
        let master = File::from(pair.master);
        let slave = File::from(pair.slave);
        for fd in [&master, &slave] {
            fcntl(fd, FcntlArg::F_SETFD(FdFlag::FD_CLOEXEC)).unwrap();
        }
        fcntl(&master, FcntlArg::F_SETFL(OFlag::O_NONBLOCK)).unwrap();
        let saved = tcgetattr(&slave).unwrap();
        let child = command
            .stdin(slave.try_clone().unwrap())
            .stdout(slave.try_clone().unwrap())
            .stderr(slave.try_clone().unwrap())
            .spawn()
            .unwrap();
        let mut terminal = Self {
            master,
            slave,
            saved,
            child,
            unread: Vec::new(),
        };
        terminal.wait_for(ENTER);
        terminal.wait_for("ForgeOS");
        let raw = tcgetattr(&terminal.slave).unwrap();
        assert!(
            !raw.local_flags
                .intersects(LocalFlags::ICANON | LocalFlags::ECHO)
        );
        terminal
    }

    fn send(&mut self, keys: &str) {
        self.master.write_all(keys.as_bytes()).unwrap();
    }

    fn wait_for(&mut self, expected: &str) {
        let deadline = Instant::now() + TIMEOUT;
        let mut buffer = [0; 8192];
        let mut start = 0;
        let mut ended = false;
        loop {
            if let Some(offset) = self.unread[start..]
                .windows(expected.len())
                .position(|window| window == expected.as_bytes())
            {
                self.unread.drain(..start + offset + expected.len());
                return;
            }
            start = self.unread.len().saturating_sub(expected.len());
            assert!(
                Instant::now() < deadline && self.unread.len() < 2 * 1024 * 1024,
                "waiting for {expected:?}: {}",
                String::from_utf8_lossy(&self.unread)
            );
            match self.master.read(&mut buffer) {
                Ok(0) => panic!("PTY closed while waiting for {expected:?}"),
                Ok(size) => self.unread.extend_from_slice(&buffer[..size]),
                Err(error) if error.kind() == ErrorKind::Interrupted => (),
                Err(error) if error.kind() == ErrorKind::WouldBlock => {
                    // A child can write its final frame after the non-blocking
                    // read above and exit before try_wait. Drain once more.
                    assert!(
                        !ended,
                        "exit before {expected:?}: {}",
                        String::from_utf8_lossy(&self.unread)
                    );
                    ended = self.child.try_wait().unwrap().is_some();
                    thread::sleep(Duration::from_millis(5));
                }
                Err(error) => panic!("PTY read failed: {error}"),
            }
        }
    }

    fn close(mut self, key: &str) {
        self.send(key);
        self.wait_for(LEAVE);
        let deadline = Instant::now() + TIMEOUT;
        loop {
            if let Some(status) = self.child.try_wait().unwrap() {
                assert!(status.success(), "{status:?}");
                break;
            }
            assert!(Instant::now() < deadline, "terminal did not exit");
            thread::sleep(Duration::from_millis(5));
        }
        let after = tcgetattr(&self.slave).unwrap();
        assert_eq!(after.input_flags, self.saved.input_flags);
        assert_eq!(after.output_flags, self.saved.output_flags);
        assert_eq!(after.local_flags, self.saved.local_flags);
        assert_eq!(after.control_flags, self.saved.control_flags);
    }
}

impl Drop for Screen {
    fn drop(&mut self) {
        let _ = self.child.kill();
        let _ = self.child.wait();
    }
}

#[test]
fn non_interactive_stdio_is_refused_before_creating_hub_state() {
    let fixture = Fixture::new();
    let output = fixture.cli().arg("tui").output().unwrap();
    assert!(!output.status.success());
    assert!(String::from_utf8_lossy(&output.stderr).contains("requires a terminal"));
    assert!(output.stdout.is_empty());
    assert!(!fixture.state.path().join("hub.sqlite3").exists());
}

#[test]
fn create_session_then_reopen_and_restore_the_terminal_on_both_exit_keys() {
    let fixture = Fixture::new();
    let mut screen = Screen::open(fixture.cli().arg("tui"));
    screen.send("n");
    screen.wait_for("New session");
    screen.send("检查流程\r");
    screen.wait_for("Session created");
    screen.close("q");

    let sessions = fixture.query(&["session", "list"]);
    assert_eq!(sessions["sessions"][0]["title"], "检查流程");
    let mut reopened = Screen::open(fixture.cli().arg("tui"));
    reopened.wait_for("检查流程");
    reopened.close("\x03");
}

#[test]
fn read_only_prompt_streams_tool_and_answer_then_reopens_without_a_provider() {
    let fixture = Fixture::new();
    let server = LocalResponses::start(vec![
        tool_stream(1, "read_file", &json!({"path":"note.txt"})),
        final_stream("Loopback answer"),
    ]);
    let mut screen = Screen::open(&mut fixture.agent(&server));
    screen.send("i");
    screen.wait_for("Ask · read-only");
    screen.send("Read the note\r");
    screen.wait_for("read_file");
    screen.wait_for("Loopback answer");
    screen.wait_for("Run completed");
    screen.close("q");
    let requests = server.finish();
    assert_eq!(requests.len(), 2);
    assert!(
        requests[0]["tools"]
            .as_array()
            .unwrap()
            .iter()
            .all(|tool| tool["name"] != "edit_file" && tool["name"] != "exec_command")
    );

    let mut reopened = Screen::open(fixture.cli().arg("tui"));
    reopened.wait_for("Loopback answer");
    reopened.close("q");
}

#[test]
fn dev_edit_stays_in_review_and_does_not_confirm_a_different_patch() {
    let fixture = Fixture::with_git();
    let server = LocalResponses::start(vec![
        tool_stream(1, "read_file", &json!({"path":"note.txt"})),
        tool_stream(
            2,
            "edit_file",
            &json!({
                "path":"note.txt", "old_text":"original text\n", "new_text":"private edit\n"
            }),
        ),
        final_stream("Edit complete"),
    ]);
    let mut screen = Screen::open(fixture.agent(&server).arg("--dev"));
    screen.send("e");
    screen.wait_for("Edit · private copy");
    screen.send("Change the note\r");
    screen.wait_for("Review ready");
    assert_eq!(server.finish().len(), 3);
    assert_eq!(fixture.note(), "original text\n");
    screen.send("\r");
    screen.wait_for("private edit");
    screen.send("a");
    screen.wait_for("Apply patch?");

    let listing = fixture.query(&["changes", "list"]);
    let item = &listing["checkpoints"][0];
    assert_eq!(item["status"], "pending");
    let workspace = Path::new(item["workspace"].as_str().unwrap());
    fs::write(workspace.join("note.txt"), "later edit\n").unwrap();
    screen.send("y");
    screen.wait_for("patch_confirmation_mismatch");
    screen.close("q");
    assert_eq!(fixture.note(), "original text\n");
    assert_eq!(
        fixture.query(&["changes", "list"])["checkpoints"][0]["status"],
        "pending"
    );
}

#[test]
fn ctrl_c_cancels_a_running_request_and_keeps_the_ui_available() {
    let fixture = Fixture::new();
    let (server, gate) = LocalResponses::start_gated(final_stream("Never sent"));
    let mut screen = Screen::open(&mut fixture.agent(&server));
    screen.send("i");
    screen.wait_for("Ask · read-only");
    screen.send("Wait for an answer\r");
    // Drain the prompt frames before blocking on the provider.
    screen.wait_for("Asking");
    gate.wait_for_request();
    screen.send("\x03");
    screen.wait_for("! cancelled");
    drop(gate);
    assert_eq!(server.finish().len(), 1);
    screen.send("n");
    screen.wait_for("New session");
    screen.send("\x03");
    screen.wait_for("Cancelled");
    screen.close("q");
    let mut reopened = Screen::open(fixture.cli().arg("tui"));
    reopened.wait_for("cancelled");
    reopened.close("q");
}

fn seed_start(seed: &support::RunFixture) {
    use forge_runtime_domain::{PROTOCOL_VERSION, RunStore, RuntimeEvent, RuntimeEventKind};

    support::fixture_store(seed)
        .append_event(&RuntimeEvent {
            v: PROTOCOL_VERSION,
            session_id: seed.conversation_id.clone(),
            run_id: "incomplete-run".into(),
            seq: 1,
            emitted_at_ms: 1,
            kind: RuntimeEventKind::RunStarted {
                prompt: "inspect the durable workspace".into(),
            },
        })
        .unwrap();
}

fn incomplete_read(started: bool) -> Fixture {
    incomplete(
        RunProvider::DeterministicRead {
            path: "README.md".into(),
        },
        started,
    )
}

fn incomplete(provider: RunProvider, started: bool) -> Fixture {
    use forge_runtime_domain::{
        BeginRun, HubStore, RUN_STORE_VERSION, RunExecution, RunLimits, RunStore,
    };
    let seed = support::fixture();
    let store = support::fixture_store(&seed);
    let project = store
        .open_project(&seed.project.path().canonicalize().unwrap())
        .unwrap();
    store
        .begin_run(&BeginRun {
            v: RUN_STORE_VERSION,
            run_id: "incomplete-run".into(),
            conversation_id: seed.conversation_id.clone(),
            prompt_id: seed.prompt_id.clone(),
            project_id: project.id,
            execution: RunExecution {
                provider,
                system_prompt: "Use only the available read-only tools to answer the user.".into(),
                allowed_read_paths: vec!["README.md".into()],
                limits: RunLimits {
                    max_turns: 4,
                    max_tool_calls: 4,
                    max_tool_output_bytes: 64 * 1024,
                    max_model_output_bytes: 64 * 1024,
                    max_model_events: 4_096,
                    max_output_tokens_per_turn: 4_096,
                },
            },
            idempotency_key: "resume-via-tui".into(),
            created_at_ms: 1,
        })
        .unwrap();
    drop(store);
    if started {
        seed_start(&seed);
    }
    Fixture {
        state: seed.state,
        project: seed.project,
    }
}

#[test]
fn resume_needs_confirmation_and_continues_the_selected_incomplete_run() {
    let fixture = incomplete_read(true);
    let mut screen = Screen::open(fixture.cli().arg("tui"));
    screen.wait_for("Incomplete");
    screen.send("2");
    screen.wait_for("incomplete-run");
    screen.send("r");
    screen.wait_for("Resume run?");
    screen.send("y");
    screen.wait_for("Read README.md successfully");
    screen.wait_for("Run completed");
    screen.close("q");
}

#[test]
fn missing_start_event_blocks_resume_instead_of_offering_confirmation() {
    let fixture = incomplete_read(false);
    let mut screen = Screen::open(fixture.cli().arg("tui"));
    screen.wait_for("no journal entry to resume");
    screen.send("r");
    screen.wait_for("! ");
    screen.close("q");
}
