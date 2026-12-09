use std::{fs, io::ErrorKind, net::TcpListener, path::Path};

use super::{CANARY, Fixture, SCHEMA, bounded_output};
use crate::support::path_text;

#[test]
fn invalid_schema_files_fail_privately_before_hub_or_http() {
    let duplicate = SCHEMA.replacen(
        "\"type\":\"object\"",
        "\"type\":\"object\",\"type\":\"object\"",
        1,
    );
    let oversized = format!("{SCHEMA}{}", " ".repeat(16 * 1024 + 1 - SCHEMA.len()));
    for bytes in [
        format!("{{\"private\":\"{CANARY}\",\"type\":").into_bytes(),
        oversized.into_bytes(),
        duplicate.into_bytes(),
        br#"{"type":"string"}"#.to_vec(),
        vec![0xff, 0xfe],
    ] {
        let fixture = Fixture::new();
        let path = fixture.workspace.path().join(format!("{CANARY}.json"));
        fs::write(&path, bytes).expect("write invalid schema fixture");
        assert_preflight_failure(&fixture, &path);
    }
}

#[test]
fn directory_and_missing_schema_fail_before_state_or_http() {
    let fixture = Fixture::new();
    let directory = fixture.workspace.path().join(CANARY);
    fs::create_dir(&directory).expect("schema directory fixture");
    assert_preflight_failure(&fixture, &directory);
    assert_preflight_failure(&fixture, &directory.join(CANARY));
}

#[cfg(unix)]
#[test]
fn symlink_and_fifo_schema_inputs_are_rejected_without_blocking() {
    use nix::{sys::stat::Mode, unistd::mkfifo};
    use std::os::unix::fs::symlink;

    let fixture = Fixture::new();
    fixture.write_schema();
    let link = fixture.workspace.path().join(format!("{CANARY}.link"));
    symlink(fixture.schema_path(), &link).expect("schema symlink fixture");
    assert_preflight_failure(&fixture, &link);
    let fifo = fixture.workspace.path().join(format!("{CANARY}.fifo"));
    mkfifo(&fifo, Mode::S_IRUSR | Mode::S_IWUSR).expect("schema FIFO fixture");
    assert_preflight_failure(&fixture, &fifo);
}

#[cfg(not(unix))]
#[test]
fn explicit_schema_is_unsupported_without_unix_descriptor_access() {
    let fixture = Fixture::new();
    fixture.write_schema();
    assert_preflight_failure(&fixture, &fixture.schema_path());
}

fn assert_preflight_failure(fixture: &Fixture, schema: &Path) {
    let listener = TcpListener::bind("127.0.0.1:0").expect("preflight HTTP tripwire");
    listener
        .set_nonblocking(true)
        .expect("nonblocking tripwire");
    let endpoint = format!(
        "http://{}/v1",
        listener.local_addr().expect("tripwire address")
    );
    let mut command = fixture.command(&endpoint, true);
    command
        .args(["agent", "--response-schema", path_text(schema)])
        .arg("inspect private schema");
    let output = bounded_output(&mut command);
    assert!(!output.status.success());
    assert!(output.stdout.is_empty());
    let stderr = String::from_utf8_lossy(&output.stderr);
    let expected = if cfg!(unix) {
        "response_schema_invalid"
    } else {
        "response_schema_unsupported"
    };
    assert!(stderr.contains(expected), "{stderr}");
    let error: serde_json::Value = serde_json::from_str(&stderr).expect("fixed JSON error");
    assert_eq!(
        error,
        serde_json::json!({"type": "agent_failed", "code": expected})
    );
    for private in [CANARY, path_text(schema), "\"private\""] {
        assert!(!stderr.contains(private), "schema detail leaked: {stderr}");
    }
    assert!(!fixture.state.path().join("hub.sqlite3").exists());
    match listener.accept() {
        Err(error) => assert_eq!(error.kind(), ErrorKind::WouldBlock),
        Ok(_) => panic!("invalid response schema reached the HTTP endpoint"),
    }
}
