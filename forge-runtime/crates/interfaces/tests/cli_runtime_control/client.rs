use std::{
    fs,
    io::{BufRead, BufReader, Read, Write},
    path::{Path, PathBuf},
    process::{Child, Command, Stdio},
    sync::mpsc::{self, Receiver, RecvTimeoutError},
    thread,
    time::{Duration, Instant},
};

use forge_runtime_domain::RunStoreError;
use forge_runtime_infrastructure::{RunExecutionGuard, SqliteHubStore};
use serde_json::{Value, json};
use tempfile::TempDir;

pub(super) const PROMPT: &str = "control-private-prompt\nsecond line";
pub(super) const MODEL: &str = "offline-test-model";
const TIMEOUT: Duration = Duration::from_secs(12);
const KEY: &str = "dummy-offline-control-key";

pub(super) struct Fixture {
    root: TempDir,
    pub project: PathBuf,
    pub state: PathBuf,
}

impl Fixture {
    pub fn new() -> Self {
        let root = TempDir::new().unwrap();
        let project = root.path().join("control-private-workspace");
        let state = root.path().join("control-private-state");
        fs::create_dir(&project).unwrap();
        fs::write(
            project.join("README.md"),
            "answer-marker\ncontrol-private-file\n",
        )
        .unwrap();
        Self {
            root,
            project,
            state,
        }
    }

    pub fn command(&self, project: &Path) -> Command {
        let mut command = Command::new(env!("CARGO_BIN_EXE_forge-runtime"));
        command
            .env_clear()
            .env("HOME", self.root.path())
            .env("TMPDIR", self.root.path())
            .env("TOKIO_WORKER_THREADS", "2")
            .current_dir(project)
            .arg("--state-dir")
            .arg(&self.state)
            .arg("-C")
            .arg(project);
        command
    }

    pub fn store(&self) -> SqliteHubStore {
        SqliteHubStore::open(self.state.join("hub.sqlite3")).unwrap()
    }

    pub fn attach_owner(&self, session: &str) {
        let db = rusqlite::Connection::open(self.state.join("hub.sqlite3")).unwrap();
        db.execute(
            "INSERT INTO conversation_owners VALUES (?1, 'issuer', 'subject', 'tenant', 1)",
            [session],
        )
        .unwrap();
    }

    // The execution lock spans the final writeback, which can finish after
    // the terminal event becomes visible to an independent reader.
    pub fn wait_for_idle(&self) {
        let path = self.state.join("hub.sqlite3");
        let deadline = Instant::now() + TIMEOUT;
        loop {
            match RunExecutionGuard::try_acquire_existing_hub(&path) {
                Ok(_guard) => return,
                Err(RunStoreError::Conflict { .. }) => {
                    assert!(Instant::now() < deadline, "worker did not release its lock");
                    thread::sleep(Duration::from_millis(10));
                }
                Err(error) => panic!("cannot check worker lock: {error:?}"),
            }
        }
    }

    pub fn control(&self) -> Client {
        Client::open(
            self.command(&self.project)
                .args(["runtime", "serve", "--control"]),
        )
    }

    pub fn observer(&self) -> Client {
        Client::open(self.command(&self.project).args(["runtime", "serve"]))
    }

    pub fn model(&self, endpoint: &str) -> Client {
        Client::open(
            self.command(&self.project)
                .env("OPENAI_API_KEY", KEY)
                .env("OPENAI_BASE_URL", endpoint)
                .args(["runtime", "serve", "--control", "--model", MODEL]),
        )
    }
}

pub(super) fn create(title: &str, key: &str) -> Value {
    json!({"v":1,"id":"new","method":"create_session","title":title,"key":key})
}

pub(super) fn submit(session: &str) -> Value {
    json!({"v":1,"id":"start","method":"submit","conversation_id":session,
        "key":"control-private-task-key","prompt":PROMPT,"read_path":"README.md"})
}

pub(super) fn scoped(method: &str, session: &str, run: &str) -> Value {
    json!({"v":1,"id":"check","method":method,"conversation_id":session,"run_id":run})
}

pub(super) fn resume(session: &str, run: &str, after: u64) -> Value {
    let mut request = scoped("resume", session, run);
    request["after_sequence"] = json!(after);
    request
}

fn private(text: &str) {
    for marker in ["control-private", "127.0.0.1", KEY] {
        assert!(
            !text.contains(marker),
            "unexpected private data on a control pipe"
        );
    }
}

pub(super) struct Client {
    child: Child,
    stdout: Receiver<String>,
    stderr: Receiver<String>,
    project_id: Option<String>,
}

impl Client {
    pub fn open(command: &mut Command) -> Self {
        let mut child = command
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .unwrap();
        let output = child.stdout.take().unwrap();
        let mut errors = child.stderr.take().unwrap();
        let (lines, stdout) = mpsc::channel();
        let (done, stderr) = mpsc::channel();
        thread::spawn(move || {
            for line in BufReader::new(output).lines() {
                if lines.send(line.unwrap()).is_err() {
                    break;
                }
            }
        });
        thread::spawn(move || {
            let mut text = String::new();
            errors.read_to_string(&mut text).unwrap();
            let _ = done.send(text);
        });
        Self {
            child,
            stdout,
            stderr,
            project_id: None,
        }
    }

    pub fn send(&mut self, bytes: &[u8]) {
        self.child.stdin.as_mut().unwrap().write_all(bytes).unwrap();
    }

    pub fn eof(&mut self) {
        drop(self.child.stdin.take());
    }

    fn reply(&self) -> Value {
        let line = self
            .stdout
            .recv_timeout(TIMEOUT)
            .expect("one flushed JSONL reply");
        assert!(line.len() < 128 * 1024, "reply exceeds the JSONL limit");
        private(&line);
        let row: Value = serde_json::from_str(&line).unwrap();
        assert_eq!(row["v"], 1, "{row}");
        if row["method"] != "result" {
            assert!(!line.contains("answer-marker"));
        }
        row
    }

    pub fn failure(&self) -> Value {
        let row = self.reply();
        assert_eq!(row["ok"], false, "{row}");
        assert!(row["error"].as_str().is_some_and(|s| !s.is_empty()));
        assert!(row.get("id").is_some());
        assert_eq!(row.as_object().unwrap().len(), 4);
        row
    }

    pub fn reject(&mut self, request: &Value) {
        self.send(format!("{request}\n").as_bytes());
        self.failure();
    }

    pub fn data(&mut self, request: &Value) -> Value {
        self.send(format!("{request}\n").as_bytes());
        let row = self.reply();
        assert_eq!(row["ok"], true, "{row}");
        assert_eq!(row["id"], request["id"]);
        assert_eq!(row["method"], request["method"]);
        let project = row["project_id"].as_str().unwrap();
        assert!(!project.is_empty());
        let selected = self.project_id.get_or_insert_with(|| project.into());
        assert_eq!(selected.as_str(), project);
        assert!(row["data"].is_object());
        row["data"].clone()
    }

    pub fn session(&mut self) -> String {
        let data = self.data(&create("Runtime control", "control-private-new-key"));
        data["conversation_id"].as_str().unwrap().to_owned()
    }

    pub fn start(&mut self, request: &Value, replay: bool) -> String {
        let data = self.data(request);
        assert_eq!(data["conversation_id"], request["conversation_id"]);
        assert_eq!(data["replayed"], replay);
        let run = data["run_id"].as_str().unwrap();
        assert!(!run.is_empty());
        run.to_owned()
    }

    pub fn terminal(&mut self, session: &str, run: &str, expected: &str) -> Value {
        let request = scoped("result", session, run);
        let deadline = Instant::now() + TIMEOUT;
        loop {
            let data = self.data(&request);
            if data["status"] != "completed" {
                assert!(data.get("answer").is_none(), "{data}");
            }
            if data["status"] != "nonterminal" {
                assert_eq!(data["status"], expected, "{data}");
                return data;
            }
            assert!(Instant::now() < deadline, "worker did not finish: {data}");
            thread::sleep(Duration::from_millis(20));
        }
    }

    // EOF must close both protocol pipes even if a worker is still running.
    pub fn close(mut self) {
        self.eof();
        let deadline = Instant::now() + TIMEOUT;
        loop {
            if let Some(status) = self.child.try_wait().unwrap() {
                assert!(status.success(), "{status}");
                break;
            }
            assert!(Instant::now() < deadline, "serve remained alive after EOF");
            thread::sleep(Duration::from_millis(10));
        }
        assert_eq!(
            self.stdout.recv_timeout(TIMEOUT),
            Err(RecvTimeoutError::Disconnected)
        );
        private(&self.stderr.recv_timeout(TIMEOUT).unwrap());
    }
}

impl Drop for Client {
    fn drop(&mut self) {
        self.eof();
        let _ = self.child.kill();
        let _ = self.child.wait();
    }
}
