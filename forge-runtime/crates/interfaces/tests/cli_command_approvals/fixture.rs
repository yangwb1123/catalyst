use super::{LocalResponses, tool_stream};
use nix::{
    sys::signal::{Signal, kill},
    unistd::Pid,
};
use serde_json::{Value, json};
use std::{
    fs::{self, File},
    path::{Path, PathBuf},
    process::{Child, Command, ExitStatus, Output, Stdio},
    thread,
    time::{Duration, Instant},
};
use tempfile::TempDir;

const LIMIT: Duration = Duration::from_secs(30);
const TICK: Duration = Duration::from_millis(25);
const PROMPT: &str = "offline-approval-prompt";
pub(super) const SCRIPT: &str = "printf reviewed >> marker.txt";
pub(super) const ARGS: &[&str] = &["--dev", "--approve-commands"];

pub(super) fn invocation(seq: usize) -> String {
    tool_stream(
        seq,
        "exec_command",
        &json!({
            "program": "/bin/sh", "argv": ["-c", SCRIPT], "cwd": ".", "timeout_ms": 5000
        }),
    )
}

pub(super) fn json_output(output: &Output) -> Value {
    assert!(output.status.success(), "{output:?}");
    serde_json::from_slice(&output.stdout).unwrap()
}

pub(super) fn refused(output: &Output) {
    assert!(!output.status.success(), "{output:?}");
    assert_ne!(output.status.code(), Some(101));
    assert!(output.stdout.is_empty(), "{output:?}");
    let text = String::from_utf8_lossy(&output.stderr);
    for forbidden in [SCRIPT, PROMPT, "dummy-offline-key"] {
        assert!(!text.contains(forbidden), "{text}");
    }
}

fn isolated(program: &str) -> Command {
    let mut command = Command::new(program);
    command
        .env_clear()
        .env("TOKIO_WORKER_THREADS", "2")
        .env("PATH", std::env::var_os("PATH").unwrap())
        .env("GIT_CONFIG_NOSYSTEM", "1")
        .env("GIT_CONFIG_GLOBAL", "/dev/null")
        .stdin(Stdio::null());
    command
}

pub(super) struct Fixture {
    pub root: TempDir,
    pub project: PathBuf,
    pub state: PathBuf,
}

impl Fixture {
    pub fn new() -> Self {
        let root = TempDir::new().unwrap();
        let project = root.path().join("project");
        fs::create_dir(&project).unwrap();
        let state = root.path().join("state");
        fs::write(project.join("note.txt"), "local content\n").unwrap();
        Self {
            root,
            project,
            state,
        }
    }

    pub fn git(&self) {
        let git = isolated("git")
            .current_dir(&self.project)
            .args(["init", "--quiet", "--template="])
            .output()
            .unwrap();
        assert!(git.status.success(), "{git:?}");
    }

    fn cli(&self) -> Command {
        let mut c = isolated(env!("CARGO_BIN_EXE_forge-runtime"));
        c.current_dir(self.root.path())
            .env("HOME", self.root.path())
            .args(["--json", "--state-dir"])
            .arg(&self.state);
        c
    }

    pub fn project_cli(&self, root: &Path) -> Command {
        let mut c = self.cli();
        c.arg("-C").arg(root);
        c
    }

    pub fn invoke(&self, args: &[&str]) -> Output {
        self.project_cli(&self.project).args(args).output().unwrap()
    }

    pub fn agent(&self, endpoint: &str, options: &[&str]) -> Command {
        let mut c = self.project_cli(&self.project);
        if !options.contains(&"--review") {
            c.args(["--idempotency-key", "test-approval-replay"]);
        }
        c.env("OPENAI_BASE_URL", endpoint)
            .env("OPENAI_API_KEY", "dummy-offline-key")
            .args(["agent", "--model", "offline-test-model"])
            .args(options)
            .arg(PROMPT);
        c
    }

    pub fn spawn(&self, server: &LocalResponses, options: &[&str]) -> Agent {
        self.spawn_command(&mut self.agent(server.endpoint(), options))
    }

    pub fn resume(&self, server: &LocalResponses, run: &str) -> Agent {
        self.spawn_command(
            self.project_cli(&self.project)
                .env("OPENAI_BASE_URL", server.endpoint())
                .env("OPENAI_API_KEY", "dummy-offline-key")
                .args(["run", "resume", run]),
        )
    }

    fn spawn_command(&self, command: &mut Command) -> Agent {
        let stdout = self.root.path().join("events");
        let stderr = self.root.path().join("errors");
        let child = command
            .stdout(File::create(&stdout).unwrap())
            .stderr(File::create(&stderr).unwrap())
            .spawn()
            .unwrap();
        Agent {
            child,
            stdout,
            stderr,
        }
    }

    pub fn show(&self, request: &Request) -> Value {
        json_output(&self.invoke(&["approvals", "command", &request.id]))
    }

    pub fn inspection(&self, request: &Request) -> Value {
        self.run_json(request, "show")["inspection"].take()
    }

    pub fn run_json(&self, request: &Request, command: &str) -> Value {
        let out = self
            .cli()
            .args(["run", command, &request.run])
            .output()
            .unwrap();
        json_output(&out)
    }

    pub fn list(&self, all: bool) -> Vec<Value> {
        let mut args = vec!["approvals", "commands"];
        if all {
            args.push("--all");
        }
        let body = json_output(&self.invoke(&args));
        assert_eq!(body["type"], "command_list");
        assert_eq!(body["truncated"], false);
        for forbidden in [
            SCRIPT,
            PROMPT,
            "dummy-offline-key",
            "/bin/sh",
            "offline-test-model",
            "127.0.0.1",
        ] {
            assert!(!body.to_string().contains(forbidden), "{body}");
        }
        let rows = body["commands"].as_array().unwrap();
        for row in rows {
            for key in ["argv", "program", "cwd", "workspace", "tool_call_id"] {
                assert!(row.get(key).is_none(), "{row}");
            }
        }
        rows.clone()
    }

    pub fn pending(&self, agent: &mut Agent) -> Request {
        let deadline = Instant::now() + LIMIT;
        loop {
            agent.assert_waiting();
            let rows = self.list(false);
            if let [row] = rows.as_slice() {
                assert_eq!(row["status"], "pending");
                return Request::parse(row);
            }
            assert!(Instant::now() < deadline, "command never became pending");
            thread::sleep(TICK);
        }
    }

    pub fn decide(&self, req: &Request, op: &str) -> Value {
        let value = json_output(&self.invoke(&req.args(op)));
        assert_eq!(value["type"], "command_decision");
        assert_eq!(value["command_id"], req.id);
        assert_eq!(value["command_sha256"], req.digest);
        assert_eq!(value["approved"], op == "approve");
        assert!(value["decided_at_ms"].is_u64());
        assert!(!value.to_string().contains(SCRIPT));
        value
    }

    pub fn marker(&self) -> PathBuf {
        self.project.join("marker.txt")
    }
}

pub(super) struct Request {
    pub id: String,
    pub digest: String,
    pub run: String,
    pub seq: u64,
}

impl Request {
    pub(super) fn parse(row: &Value) -> Self {
        let id = row["command_id"].as_str().unwrap();
        assert!(id.starts_with("cmd-") && id.len() == 36);
        assert!(id[4..].bytes().all(|b| b.is_ascii_hexdigit()));
        let digest = row["command_sha256"].as_str().unwrap();
        assert_eq!(digest.len(), 64);
        assert!(digest.bytes().all(|b| b.is_ascii_hexdigit()));
        assert!(row["created_at_ms"].as_u64().unwrap() < row["expires_at_ms"].as_u64().unwrap());
        Self {
            id: id.into(),
            digest: digest.into(),
            run: row["run_id"].as_str().unwrap().into(),
            seq: row["tool_started_sequence"].as_u64().unwrap(),
        }
    }
    pub fn args<'a>(&'a self, op: &'a str) -> [&'a str; 5] {
        ["approvals", op, &self.id, "--confirm", &self.digest]
    }
}

pub(super) struct Agent {
    child: Child,
    stdout: PathBuf,
    stderr: PathBuf,
}

impl Agent {
    pub fn interrupt(&mut self) {
        kill(
            Pid::from_raw(i32::try_from(self.child.id()).unwrap()),
            Signal::SIGINT,
        )
        .unwrap();
    }
    pub fn kill(&mut self) {
        self.child.kill().unwrap();
        assert!(!self.child.wait().unwrap().success());
    }
    pub fn assert_waiting(&mut self) {
        if let Some(status) = self.child.try_wait().unwrap() {
            panic!("unexpected Agent exit {:?}", self.output(status));
        }
    }
    fn output(&self, status: ExitStatus) -> Output {
        Output {
            status,
            stdout: fs::read(&self.stdout).unwrap(),
            stderr: fs::read(&self.stderr).unwrap(),
        }
    }
    pub fn finish(mut self, expected: i32) -> Vec<Value> {
        let deadline = Instant::now() + LIMIT;
        loop {
            if let Some(status) = self.child.try_wait().unwrap() {
                let out = self.output(status);
                assert_eq!(status.code(), Some(expected), "{out:?}");
                return String::from_utf8(out.stdout)
                    .unwrap()
                    .lines()
                    .map(|line| serde_json::from_str(line).unwrap())
                    .collect();
            }
            assert!(Instant::now() < deadline, "Agent never finished");
            thread::sleep(TICK);
        }
    }
}

impl Drop for Agent {
    fn drop(&mut self) {
        let _ = self.child.kill();
        let _ = self.child.wait();
    }
}
