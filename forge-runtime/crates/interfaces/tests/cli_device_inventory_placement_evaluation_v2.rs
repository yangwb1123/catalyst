use std::{
    io::Write,
    path::Path,
    process::{Command, Stdio},
};

use serde_json::{Value, json};
use tempfile::NamedTempFile;

const FIXTURE: &str = include_str!(
    "../../../../docs/contracts/fixtures/forge-device-inventory-placement-evaluation-v2.json"
);

fn fixture_path() -> std::path::PathBuf {
    Path::new(env!("CARGO_MANIFEST_DIR")).join(
        "../../../docs/contracts/fixtures/forge-device-inventory-placement-evaluation-v2.json",
    )
}

fn run_path(path: &Path, json: bool) -> std::process::Output {
    let mut command = Command::new(env!("CARGO_BIN_EXE_forge-runtime"));
    if json {
        command.arg("--json");
    }
    command
        .args(["device", "inventory", "placement-evaluation-v2", "--input"])
        .arg(path)
        .output()
        .expect("run v2 placement evaluation")
}

#[test]
fn placement_evaluation_v2_fixture_is_compared_without_selecting() {
    let output = run_path(&fixture_path(), true);
    assert!(
        output.status.success(),
        "command failed: {}",
        String::from_utf8_lossy(&output.stderr)
    );
    let value: Value = serde_json::from_slice(&output.stdout).expect("JSON output");
    assert_eq!(
        value["schema_version"],
        "forge.device-inventory-placement-evaluation/v2"
    );
    assert_eq!(value["evaluation_mode"], "offline_static_only");
    assert_eq!(value["eligible_candidate_count"], 0);
    assert_eq!(value["selected_device_id"], Value::Null);
    assert_eq!(value["selected_instance_id"], Value::Null);
    assert_eq!(value["decisions"][0]["reservation_state"], "reserved");
    assert_eq!(value["decisions"][0]["gpu_count"], 2);
    assert_eq!(
        value["decisions"][0]["available_gpu_memory_bytes"],
        17_179_869_184_u64
    );
    assert_eq!(value["decisions"][0]["matches_requirements"], false);
    assert_eq!(value["authority"]["placement_selected"], false);
    assert_eq!(value["authority"]["reservation_created"], false);
    assert_eq!(value["authority"]["execution_authorized"], false);
}

fn run_document(input: &[u8]) -> std::process::Output {
    let file = NamedTempFile::new().expect("temporary fixture input");
    std::fs::write(file.path(), input).expect("write fixture input");
    run_path(file.path(), false)
}

fn run_mutated(mutate: impl FnOnce(&mut Value)) -> std::process::Output {
    let mut fixture: Value = serde_json::from_str(FIXTURE).expect("fixture JSON");
    mutate(&mut fixture);
    run_document(&serde_json::to_vec(&fixture).expect("fixture JSON"))
}

fn assert_identity_and_shape_mutations_rejected() {
    let output = run_mutated(|fixture| {
        fixture["authority"]["placement_selected"] = Value::Bool(true);
    });
    assert!(!output.status.success());

    let duplicate = FIXTURE.replacen(
        "\"evaluation_mode\"",
        "\"evaluation_mode\":\"duplicate\",\"evaluation_mode\"",
        1,
    );
    assert!(!run_document(duplicate.as_bytes()).status.success());

    let output = run_mutated(|fixture| fixture["unexpected"] = Value::Bool(true));
    assert!(!output.status.success());

    let output = run_mutated(|fixture| {
        fixture["observation"]["devices"][0]["device"]["os"] = Value::String("Linux".into());
    });
    assert!(!output.status.success());

    let output = run_mutated(|fixture| {
        fixture["observation"]["devices"][0]["device"]["architecture"] =
            Value::String("amd64☃".into());
    });
    assert!(!output.status.success());

    let output = run_mutated(|fixture| {
        let first = fixture["observation"]["devices"][0].clone();
        fixture["observation"]["devices"]
            .as_array_mut()
            .expect("devices")
            .push(first);
    });
    assert!(!output.status.success());
}

fn assert_exhausted_cpu_observation_accepted() {
    let output = run_mutated(|fixture| {
        fixture["observation"]["devices"][0]["device"]["available_cpu_cores"] = json!(0);
        fixture["expected"][0]["exclusion_reasons"] = json!([
            "concurrency_capacity_insufficient",
            "cpu_cores_insufficient",
            "data_residency_zone_mismatch",
            "declared_lease_expired",
            "device_reserved",
            "sandbox_floor_unmet",
            "snapshot_stale",
            "trust_zone_unconfirmed"
        ]);
    });
    assert!(
        output.status.success(),
        "zero available CPU is a valid exhausted-resource observation"
    );
}

fn assert_runtime_and_lease_mutations_rejected() {
    let output = run_mutated(|fixture| {
        fixture["observation"]["devices"][0]["device"]["runtimes"] = json!(["oci/container"]);
    });
    assert!(!output.status.success());

    let output = run_mutated(|fixture| {
        fixture["observation"]["devices"][0]["device"]["runtimes"] = json!(["r".repeat(65)]);
    });
    assert!(!output.status.success());

    let output = run_mutated(|fixture| {
        fixture["observation"]["devices"][0]["device"]["lease_expires_at_ms"] = 100_999_u64.into();
    });
    assert!(!output.status.success());

    let output = run_mutated(|fixture| {
        fixture["observation"]["devices"][0]["device"]["lease_expires_at_ms"] = 700_001_u64.into();
    });
    assert!(!output.status.success());
}

#[test]
fn placement_evaluation_v2_rejects_unknown_authority_and_duplicate_keys() {
    assert_identity_and_shape_mutations_rejected();
    assert_exhausted_cpu_observation_accepted();
    assert_runtime_and_lease_mutations_rejected();
}

#[test]
fn placement_evaluation_v2_supports_bounded_stdin_without_a_device_request() {
    let mut child = Command::new(env!("CARGO_BIN_EXE_forge-runtime"))
        .args([
            "--json",
            "device",
            "inventory",
            "placement-evaluation-v2",
            "--input",
            "-",
        ])
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .expect("spawn v2 placement evaluation");
    child
        .stdin
        .take()
        .expect("stdin")
        .write_all(FIXTURE.as_bytes())
        .expect("write v2 fixture");
    let output = child
        .wait_with_output()
        .expect("wait for v2 placement evaluation");
    assert!(
        output.status.success(),
        "command failed: {}",
        String::from_utf8_lossy(&output.stderr)
    );
    let value: Value = serde_json::from_slice(&output.stdout).expect("JSON output");
    assert_eq!(value["decisions"].as_array().expect("decisions").len(), 2);
    assert!(!String::from_utf8_lossy(&output.stdout).contains("/api/v1/devices"));
}

#[test]
fn placement_evaluation_v2_text_output_is_metadata_only() {
    let output = run_path(&fixture_path(), false);
    assert!(output.status.success());
    let text = String::from_utf8(output.stdout).expect("text output");
    assert!(text.contains("offline placement evaluation [offline_static_only]"));
    assert!(text.contains("reservation=reserved"));
    assert!(text.contains("gpus=2"));
    assert!(text.contains("selected=none"));
    assert!(text.contains("execution_authorized=false"));
    assert!(!text.contains("/api/v1/devices"));
}
