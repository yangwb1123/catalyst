use super::{Fixture, PROMPT, RunStore, Value, original_submission, seed_request, submit};
use std::{
    io::Write,
    process::{Output, Stdio},
};

fn invoke(f: &Fixture, args: &[&str], prompt: &[u8]) -> Output {
    let mut proc = f
        .command(&f.project)
        .arg("runtime")
        .args(args)
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .unwrap();
    proc.stdin.take().unwrap().write_all(prompt).unwrap();
    proc.wait_with_output().unwrap()
}

fn check(output: &Output, success: bool) -> Value {
    assert!(
        output.stderr.is_empty(),
        "{}",
        String::from_utf8_lossy(&output.stderr)
    );
    let text = std::str::from_utf8(&output.stdout).unwrap();
    assert!(!text.contains("control-private"));
    assert_eq!(text.lines().count(), 1);
    let reply: Value = serde_json::from_str(text).unwrap();
    assert_eq!(output.status.success(), success, "{reply}");
    assert_eq!(reply["id"], "cli");
    assert_eq!(reply["ok"], success, "{reply}");
    reply
}

#[test]
fn one_shot_and_persistent_clients_share_a_single_seed_and_receipt() {
    let f = Fixture::new();
    let mut client = f.control();
    let session = client.session();
    let args = [
        "submit",
        &session,
        "--key",
        "control-private-task-key",
        "--read",
        "README.md",
        "-",
    ];
    let first = check(&invoke(&f, &args, PROMPT.as_bytes()), true);
    assert_eq!(first["data"]["replayed"], false);
    let run = first["data"]["run_id"].as_str().unwrap();
    assert_eq!(client.start(&submit(&session), true), run);
    let err = check(&invoke(&f, &args, b"control-private-different"), false);
    assert_eq!(err["error"], "conflict");
    client.terminal(&session, run, "completed");
    client.close();
    let receipt = check(&invoke(&f, &args, PROMPT.as_bytes()), true);
    assert_eq!(receipt["data"]["replayed"], true);
    assert_eq!(receipt["data"]["run_id"], run);
    f.wait_for_idle();
    assert_eq!(f.store().list_runs(None, 10).unwrap().len(), 1);
}

#[test]
fn one_shot_resume_uses_the_current_head_and_an_explicit_confirmation() {
    let f = Fixture::new();
    let (session, source) = original_submission(&f);
    let store = f.store();
    let run = store
        .begin_run_with_prompt(&seed_request(&f, &source, "a"))
        .unwrap()
        .run
        .run_id;
    let mut args = vec!["resume", &session, &run, "--after-sequence", "1"];
    let rejected = invoke(&f, &args, b"");
    assert_eq!(rejected.status.code(), Some(2));
    args.push("--confirm");
    assert_eq!(check(&invoke(&f, &args, b""), false)["error"], "conflict");
    assert_eq!(store.inspect_run(&run).unwrap().events.len(), 2);
    args[4] = "2";
    let receipt = check(&invoke(&f, &args, b""), true);
    assert_eq!(receipt["data"]["run_id"], run);
    assert_eq!(receipt["data"]["after_sequence"], 2);
    let mut client = f.control();
    client.terminal(&session, &run, "completed");
    client.close();
    f.wait_for_idle();
    assert_eq!(check(&invoke(&f, &args, b""), false)["error"], "conflict");
}

#[test]
fn one_shot_submit_requires_one_explicit_profile_and_stdin() {
    let f = Fixture::new();
    for args in [
        "submit s --key k --read file control-private-argv",
        "submit s --key k --model m --read file -",
        "submit s --read file --read other --key k -",
        "submit s --key k --model m --dev -",
        "submit s --key k --key k --model m -",
        "submit s --key k -",
        "submit s --read file -",
        "submit s --key k --model m - --confirm",
        "resume s r --after-sequence 0 --confirm",
        "resume s r --after-sequence 1 --after-sequence 2 --confirm",
        "resume s r --confirm --model m --dev",
    ] {
        let output = invoke(&f, &args.split_whitespace().collect::<Vec<_>>(), b"");
        assert_eq!(output.status.code(), Some(2), "{args}");
        assert!(output.stdout.is_empty());
        assert!(!String::from_utf8_lossy(&output.stderr).contains("control-private"));
    }
    assert!(!f.state.exists());
}

#[test]
fn malformed_or_over_budget_stdin_is_rejected_before_opening_state() {
    let f = Fixture::new();
    let args = [
        "submit",
        "session",
        "--read",
        "README.md",
        "--key",
        "key",
        "-",
    ];
    for (input, code) in [
        (vec![0xff], "invalid_request"),
        (vec![b' '], "invalid_request"),
        (vec![b'a'; 16 * 1024], "request_too_large"),
        (vec![b'"'; 9 * 1024], "request_too_large"),
    ] {
        let reply = check(&invoke(&f, &args, &input), false);
        assert_eq!(reply["error"], code);
    }
    assert!(!f.state.exists());
}

#[test]
fn generic_resume_cannot_skip_the_control_sequence_and_owner_checks() {
    let f = Fixture::new();
    let (session, source) = original_submission(&f);
    let store = f.store();
    let run = store
        .begin_run_with_prompt(&seed_request(&f, &source, "d"))
        .unwrap()
        .run
        .run_id;
    let before = store.inspect_run(&run).unwrap();
    for owned in [false, true] {
        if owned {
            f.attach_owner(&session);
        }
        let output = f
            .command(&f.project)
            .args(["run", "resume", &run])
            .output()
            .unwrap();
        assert!(!output.status.success());
        assert!(String::from_utf8_lossy(&output.stderr).contains("runtime resume"));
        assert_eq!(store.inspect_run(&run).unwrap(), before);
    }
}

#[test]
fn legacy_demo_flags_never_echo_the_submission_or_read_a_file_for_it() {
    let f = Fixture::new();
    for flag in ["--read", "--workspace"] {
        let output = f
            .command(&f.project)
            .args([
                flag,
                if flag == "--read" { "README.md" } else { "." },
                "runtime",
                "submit",
                "s",
                "--key",
                "control-private-key",
                "--read",
                "README.md",
                "-",
            ])
            .output()
            .unwrap();
        assert_eq!(output.status.code(), Some(2));
        assert!(output.stdout.is_empty());
        assert!(!String::from_utf8_lossy(&output.stderr).contains("control-private"));
    }
    assert!(!f.state.exists());
}

#[cfg(target_os = "linux")]
#[test]
fn connected_controller_can_start_a_worker_after_its_installed_path_is_removed() {
    use std::{fs, process::Command};
    let f = Fixture::new();
    let binary = f.project.join("installed-forge-runtime");
    let original = env!("CARGO_BIN_EXE_forge-runtime");
    if fs::hard_link(original, &binary).is_err() {
        fs::copy(original, &binary).unwrap();
    }
    let mut client = super::Client::open(
        Command::new(&binary)
            .env_clear()
            .env("TOKIO_WORKER_THREADS", "2")
            .arg("--state-dir")
            .arg(&f.state)
            .arg("-C")
            .arg(&f.project)
            .args(["runtime", "serve", "--control"]),
    );
    let session = client.session();
    fs::remove_file(binary).unwrap();
    let run = client.start(&submit(&session), false);
    client.terminal(&session, &run, "completed");
    client.close();
    f.wait_for_idle();
}
