use super::*;

fn start(script: &str, input: Option<String>) -> Job {
    let mut command = Command::new("/bin/sh");
    command.args(["-c", script]);
    Job::start(command, input).unwrap()
}

fn next(job: &mut Job) -> Event {
    let until = Instant::now() + Duration::from_secs(10);
    loop {
        if let Some(event) = job.poll() {
            return event;
        }
        assert!(Instant::now() < until, "child timed out");
        thread::sleep(Duration::from_millis(1));
    }
}

fn row(job: &mut Job) -> Value {
    let Event::Row(value) = next(job) else {
        panic!("expected a row")
    };
    value
}

fn end(job: &mut Job, expected: Option<i32>, diagnostic: Option<&str>) {
    let Event::End { code, error } = next(job) else {
        panic!("expected End")
    };
    assert_eq!(code, expected, "diagnostic: {error:?}");
    assert_eq!(error.as_deref(), diagnostic);
    assert!(job.poll().is_none());
}

#[test]
fn writes_exact_prompt_to_stdin_then_closes_and_reads_both_json_formats() {
    let text = "多行\n$HOME && | > $() < ".repeat(5_000);
    let prompt = serde_json::json!({"text": text}).to_string();
    let mut job = start(
        r#"printf '{\n  "part": {\n    "a": 1\n  }\n}\n'; cat; printf '\n{"done":true}\n'"#,
        Some(prompt),
    );
    assert_eq!(row(&mut job)["part"]["a"], 1);
    assert_eq!(row(&mut job)["text"], text);
    assert_eq!(row(&mut job)["done"], true);
    end(&mut job, Some(0), None);
}

#[test]
fn stable_diagnostic_survives_a_briefly_inherited_output_pipe() {
    let mut job = start(
        r#"sleep 0.15 & echo '{"type":"approvals_failed","code":"command_not_pending"}' >&2; exit 1"#,
        None,
    );
    end(&mut job, Some(1), Some("command_not_pending"));
}

#[test]
fn reports_only_stable_errors() {
    let mut job = start(
        r#"echo '{"type":"changes_failed","code":"patch_confirmation_mismatch"}' >&2; exit 1"#,
        None,
    );
    end(&mut job, Some(1), Some("patch_confirmation_mismatch"));
    for script in [
        "echo 'private content' >&2; exit 1",
        r#"echo '{"type":"agent_failed","code":"bad\u001b[2J"}' >&2; exit 1"#,
        r#"echo '{"type":"unknown","code":"sensitive"}' >&2; exit 1"#,
    ] {
        let mut job = start(script, None);
        end(&mut job, Some(1), Some("command_failed"));
    }
}

#[test]
fn reports_corrupt_records_and_incomplete_success() {
    let mut malformed = start("echo '{}'; echo malformed", None);
    assert_eq!(row(&mut malformed), serde_json::json!({}));
    end(&mut malformed, None, Some("invalid_child_json"));
    let mut bad = start("echo 42", None);
    end(&mut bad, None, Some("invalid_child_record"));
    let mut empty = start("exit 0", None);
    end(&mut empty, None, Some("incomplete_child_exchange"));
}

#[test]
fn sends_interrupt_to_child_and_streams_its_final_events() {
    let script = r#"
        trap 'echo "{\"stopped\":true}"; exit 2' INT
        echo '{"ready":true}'
        while :; do :; done
    "#;
    let mut job = start(script, None);
    assert_eq!(row(&mut job)["ready"], true);
    assert!(job.poll().is_none());
    job.cancel();
    assert_eq!(row(&mut job)["stopped"], true);
    end(&mut job, Some(2), Some("command_failed"));
}

#[test]
fn drop_releases_blocked_sender_and_reaps_the_process() {
    let mut job = start(r#"echo "{\"pid\":$$}"; while :; do echo '{}'; done"#, None);
    let pid = i32::try_from(row(&mut job)["pid"].as_u64().unwrap()).unwrap();
    drop(job);
    assert_eq!(
        kill(Pid::from_raw(pid), None),
        Err(nix::errno::Errno::ESRCH)
    );
}

#[test]
fn cancellation_bypasses_backpressure_but_preserves_queued_rows() {
    let script = r#"
        trap 'exit 2' INT
        printf '{"ready":true}\n{}\n{}\n{}\n{}\n{}\n{}\n{}\n{}\n'
        while :; do :; done
    "#;
    let mut job = start(script, None);
    assert_eq!(row(&mut job)["ready"], true);
    job.cancel();
    let until = Instant::now() + Duration::from_secs(5);
    while job.control.child().try_wait().unwrap().is_none() {
        assert!(
            Instant::now() < until,
            "cancellation must not require polling"
        );
        thread::sleep(Duration::from_millis(5));
    }
    for _ in 0..8 {
        assert_eq!(row(&mut job), serde_json::json!({}));
    }
    end(&mut job, Some(2), Some("command_failed"));
}

#[test]
fn rejects_oversized_diagnostics_without_displaying_the_contents() {
    let mut job = start("printf '%9000s' secret >&2", None);
    end(&mut job, None, Some("child_diagnostic_too_large"));
}
