//! Open a single observer before a separate Agent starts. Keep it connected
//! across commits and confirm a new observer can take over without credentials.
#[allow(dead_code)]
#[path = "cli_agent_e2e_support/mod.rs"]
mod responses;
#[allow(dead_code)]
mod support;

use std::{
    io::{BufRead, BufReader, Write},
    process::{Child, Command, Stdio},
    sync::mpsc::{self, Receiver},
    thread,
    time::Duration,
};

use responses::{LocalResponses, final_stream};
use serde_json::{Value, json};
use support::{RunFixture, assert_success, fixture, parse_jsonl};

fn command(f: &RunFixture) -> Command {
    let mut cmd = Command::new(env!("CARGO_BIN_EXE_forge-runtime"));
    cmd.arg("--state-dir")
        .arg(f.state.path())
        .arg("-C")
        .arg(f.project.path())
        .env_remove("OPENAI_API_KEY")
        .env_remove("OPENAI_BASE_URL");
    cmd
}

struct Client {
    process: Child,
    replies: Receiver<String>,
}

impl Client {
    fn open(f: &RunFixture) -> Self {
        let mut process = command(f)
            .args(["runtime", "serve"])
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .spawn()
            .unwrap();
        let stdout = process.stdout.take().unwrap();
        let (send, replies) = mpsc::channel();
        thread::spawn(move || {
            for line in BufReader::new(stdout).lines() {
                if send.send(line.unwrap()).is_err() {
                    break;
                }
            }
        });
        Self { process, replies }
    }

    fn send(&mut self, request: &Value) {
        writeln!(self.process.stdin.as_mut().unwrap(), "{request}").unwrap();
    }

    fn page(&self, id: &str) -> Value {
        let line = self.replies.recv_timeout(Duration::from_secs(15)).unwrap();
        for forbidden in [
            "observation-private",
            "dummy-offline",
            "127.0.0.1",
            "README.md",
        ] {
            assert!(!line.contains(forbidden));
        }
        let reply: Value = serde_json::from_str(&line).unwrap();
        assert_eq!(reply["id"], id);
        assert_eq!(reply["ok"], true, "{reply}");
        reply["data"].clone()
    }

    fn request(&mut self, request: &Value) -> Value {
        self.send(request);
        self.page(request["id"].as_str().unwrap())
    }
}

impl Drop for Client {
    fn drop(&mut self) {
        drop(self.process.stdin.take());
        let _ = self.process.kill();
        let _ = self.process.wait();
    }
}

fn agent(f: &RunFixture, endpoint: &str) -> Child {
    command(f)
        .env("OPENAI_API_KEY", "dummy-offline-key")
        .env("OPENAI_BASE_URL", endpoint)
        .args(["--json", "agent", "--session", &f.conversation_id])
        .args([
            "--model",
            "offline-test-model",
            "observation-private question",
        ])
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .unwrap()
}

#[test]
fn one_service_observes_new_runs_and_long_polls_without_blocking_the_writer() {
    let f = fixture();
    let mut client = Client::open(&f);
    let list = json!({"v":1,"id":"list","method":"runs","conversation_id":f.conversation_id});
    assert_eq!(client.request(&list)["runs"], json!([]));

    let (server, gate) = LocalResponses::start_gated(final_stream("observation-private answer"));
    let writer = agent(&f, server.endpoint());
    gate.wait_for_request();
    let run = client.request(&list)["runs"][0]["run_id"].clone();
    assert!(run.is_string());
    let mut request = json!({
        "v":1,"id":"stream","method":"events","conversation_id":f.conversation_id,"run_id":run
    });
    let begun = client.request(&request);
    assert_eq!(begun["status"], "nonterminal");
    assert_eq!(begun["events"][0]["seq"], 1);
    assert_eq!(begun["has_more"], false);
    request["cursor"] = begun["next_cursor"].clone();
    request["wait_ms"] = json!(5000);
    client.send(&request);
    gate.release();

    let update = client.page("stream");
    assert_eq!(update["timed_out"], false);
    assert_eq!(update["after_sequence"], begun["scanned_through_sequence"]);
    assert_eq!(
        update["events"][0]["seq"],
        begun["latest_sequence"].as_u64().unwrap() + 1
    );
    let output = writer.wait_with_output().unwrap();
    assert_success(&output);
    assert_eq!(server.finish().len(), 1);
    let end = client.request(&list)["runs"][0].clone();
    assert_eq!(end["status"], "completed");
    assert_eq!(
        end["latest_sequence"],
        parse_jsonl(&output).last().unwrap()["seq"]
    );
    drop(client);

    let mut other = Client::open(&f);
    let resumed = other.request(&request);
    assert_eq!(resumed["events"][0], update["events"][0]);
    assert_eq!(
        resumed["events"].as_array().unwrap().last().unwrap()["type"],
        "run_finished"
    );
    assert_eq!(resumed["scanned_through_sequence"], end["latest_sequence"]);
}

#[test]
fn an_initial_open_failure_does_not_poison_the_service_or_create_a_hub() {
    let mut f = fixture();
    f.state = tempfile::tempdir().unwrap();
    let mut client = Client::open(&f);
    let request = json!({"v":1,"id":"first","method":"sessions"});
    client.send(&request);
    let failure = client
        .replies
        .recv_timeout(Duration::from_secs(15))
        .unwrap();
    let reply: Value = serde_json::from_str(&failure).unwrap();
    assert_eq!(reply["id"], "first");
    assert_eq!(reply["ok"], false);
    assert!(!f.state.path().join("hub.sqlite3").exists());

    let created = command(&f)
        .args(["--json", "session", "new", "--title", "late session"])
        .output()
        .unwrap();
    assert_success(&created);
    let sessions = client.request(&request);
    assert_eq!(sessions["sessions"][0]["title"], "late session");
    let session = sessions["sessions"][0]["id"].as_str().unwrap();
    drop(client);
    let check = Command::new(env!("CARGO_BIN_EXE_forge-runtime"))
        .arg("--state-dir")
        .arg(f.state.path())
        .args(["run", "list", session])
        .output()
        .unwrap();
    assert_success(&check);
}

#[test]
fn long_lived_client_sees_commits_across_writer_restarts_and_respects_session_ownership() {
    let f = fixture();
    let db = f.state.path().join("hub.sqlite3");
    let mut client = Client::open(&f);
    let request = json!({"v":1,"id":"observe","method":"sessions"});
    let initial = client.request(&request);
    assert_eq!(initial["sessions"][0]["id"], f.conversation_id);
    for title in ["first", "second", "third"] {
        let writer = rusqlite::Connection::open(&db).unwrap();
        writer
            .execute(
                "UPDATE conversations SET title=?1 WHERE id=?2",
                [title, &f.conversation_id],
            )
            .unwrap();
        assert_eq!(client.request(&request)["sessions"][0]["title"], title);
        drop(writer);
        assert_eq!(client.request(&request)["sessions"][0]["title"], title);
    }
    let writer = rusqlite::Connection::open(&db).unwrap();
    writer
        .execute(
            "INSERT INTO conversation_owners VALUES (?1, 'issuer', 'subject', 'tenant', 1)",
            [&f.conversation_id],
        )
        .unwrap();
    assert_eq!(client.request(&request)["sessions"], json!([]));
    drop(writer);
    assert_eq!(client.request(&request)["sessions"], json!([]));
}

#[test]
fn an_active_writer_can_commit_while_the_service_validates_each_snapshot() {
    let f = fixture();
    let mut client = Client::open(&f);
    let request = json!({"v":1,"id":"live","method":"sessions"});
    assert_eq!(
        client.request(&request)["sessions"][0]["id"],
        f.conversation_id
    );
    let db = f.state.path().join("hub.sqlite3");
    let (ready, initial) = mpsc::channel();
    let (stop, shutdown) = mpsc::channel();
    let writer = thread::spawn(move || {
        let db = rusqlite::Connection::open(db).unwrap();
        let mut counter = 0;
        loop {
            counter += 1;
            db.execute(
                "UPDATE conversations SET title=?1",
                [format!("tick {counter}")],
            )
            .unwrap();
            if counter == 1 {
                ready.send(()).unwrap();
            }
            if !matches!(
                shutdown.recv_timeout(Duration::from_millis(3)),
                Err(mpsc::RecvTimeoutError::Timeout)
            ) {
                return counter;
            }
        }
    });
    initial.recv_timeout(Duration::from_secs(10)).unwrap();
    for _ in 0..3 {
        let page = client.request(&request);
        let title = page["sessions"][0]["title"].as_str().unwrap();
        assert!(title.starts_with("tick "));
    }
    stop.send(()).unwrap();
    let end = writer.join().unwrap();
    assert_eq!(
        client.request(&request)["sessions"][0]["title"],
        format!("tick {end}")
    );
}
