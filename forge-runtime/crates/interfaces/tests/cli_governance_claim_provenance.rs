use std::{
    collections::BTreeMap,
    ffi::OsString,
    fs,
    io::Write,
    path::Path,
    process::{Command, Output, Stdio},
    time::SystemTime,
};

use forge_runtime_domain::governance_contract::{
    EvidenceType, GovernanceRecord, LocatorType, decode_canonical_record,
};
use rusqlite::Connection;
use serde_json::{Value, json};
use sha2::{Digest, Sha256};
use tempfile::TempDir;

const GOLDEN: &str =
    include_str!("../../../../docs/contracts/fixtures/governance-evidence-claim-v1.json");
const SUPPORT: &str = "evr-0001";
const CONTRADICTION: &str = "evr-0002";
const ANCESTOR_EVIDENCE: &str = "evr-0003";
const ANCESTOR: &str = "kcr-0001";
const ROOT: &str = "kcr-0002";
const PRIVATE_REASONING: &str = "private-synthetic-provenance-reasoning";
const PRIVATE_LOCATOR: &str = "proof-only/private-synthetic-source.txt";

#[test]
fn provenance_reads_exact_root_transitive_sources_and_no_payload() {
    let state = private_state();
    let expected = append_fixture(state.path());
    checkpoint(state.path());
    let before = state_image(state.path());

    let output = provenance(state.path(), &[ROOT]);
    let actual = success_json(&output);
    assert!(output.stderr.is_empty());
    for raw_piece in [
        PRIVATE_REASONING,
        PRIVATE_LOCATOR,
        "构建通过",
        "harness/agent_engineering_check.py",
        path_text(state.path()),
    ] {
        assert!(!String::from_utf8_lossy(&output.stdout).contains(raw_piece));
    }
    assert_eq!(actual, expected);

    let replay = provenance(state.path(), &[ROOT]);
    assert!(replay.status.success() && replay.stderr.is_empty());
    assert_eq!(
        replay.stdout, output.stdout,
        "same checkpoint replays exactly"
    );
    assert_eq!(state_image(state.path()), before, "read changed state");
}

#[test]
fn provenance_rejects_bad_selectors_and_extra_arguments_without_writes() {
    let state = private_state();
    append_fixture(state.path());
    checkpoint(state.path());
    let before = state_image(state.path());
    for arguments in [
        vec!["kcr-absent"],
        vec![SUPPORT],
        vec!["bad\nid"],
        vec![],
        vec![ROOT, "extra"],
        vec![ROOT, "--include-record"],
    ] {
        assert_failure(&provenance(state.path(), &arguments));
        assert_eq!(
            state_image(state.path()),
            before,
            "{arguments:?} wrote state"
        );
    }
}

#[test]
fn provenance_does_not_create_an_empty_or_absent_state_path() {
    let state = private_state();
    let missing = state.path().join("state-not-present");
    let before = state_image(state.path());
    for path in [state.path(), missing.as_path()] {
        assert_failure(&provenance(path, &[ROOT]));
        assert_failure(&provenance(path, &["bad\nid"]));
    }
    assert!(!missing.exists());
    assert_eq!(state_image(state.path()), before);
}

#[test]
fn provenance_never_selects_ambient_state_and_keeps_human_output_nonauthoritative() {
    let state = private_state();
    append_fixture(state.path());
    checkpoint(state.path());
    let before = state_image(state.path());
    let ambient = Command::new(env!("CARGO_BIN_EXE_forge-runtime"))
        .env_clear()
        .env("FORGE_RUNTIME_HOME", state.path())
        .args(["--json", "governance", "journal", "provenance", ROOT])
        .output()
        .expect("invoke without explicit state");
    assert_failure(&ambient);
    assert!(String::from_utf8_lossy(&ambient.stderr).contains("requires explicit --state-dir"));

    let human = Command::new(env!("CARGO_BIN_EXE_forge-runtime"))
        .env_clear()
        .args([
            "--state-dir",
            path_text(state.path()),
            "governance",
            "journal",
            "provenance",
            ROOT,
        ])
        .output()
        .expect("invoke human mode");
    assert!(human.status.success() && human.stderr.is_empty());
    let out = String::from_utf8(human.stdout).expect("human output is UTF-8");
    assert!(out.contains("recorded_provenance_only_no_truth_or_authority"));
    assert!(out.contains(&format!("Evidence {SUPPORT}")));
    assert!(out.contains(&format!("{ROOT} contradicting_evidence {CONTRADICTION}")));
    assert!(!out.contains(PRIVATE_REASONING) && !out.contains(PRIVATE_LOCATOR));
    assert_eq!(state_image(state.path()), before);
}

#[test]
fn provenance_rejects_hot_wal_until_the_original_state_is_checkpointed() {
    let state = private_state();
    let expected = append_fixture(state.path());
    checkpoint(state.path());
    let writer = Connection::open(state.path().join("hub.sqlite3")).expect("WAL writer");
    writer
        .pragma_update(None, "wal_autocheckpoint", 0)
        .expect("keep the WAL hot");
    writer
        .execute(
            "INSERT INTO groups(id,name,idempotency_key,created_at_ms) VALUES(?1,?2,?3,?4)",
            (
                "provenance-hot",
                "Unrelated hot WAL",
                "provenance-hot-key",
                1_i64,
            ),
        )
        .expect("commit unrelated state into live WAL");
    assert!(
        fs::metadata(state.path().join("hub.sqlite3-wal"))
            .expect("retained WAL")
            .len()
            > 0
    );
    let before = state_image(state.path());
    assert_failure(&provenance(state.path(), &[ROOT]));
    assert_eq!(
        state_image(state.path()),
        before,
        "reader modified live state"
    );
    drop(writer);
    checkpoint(state.path());
    let actual = success_json(&provenance(state.path(), &[ROOT]));
    assert_eq!(actual, expected);
}

fn append_fixture(state: &Path) -> Value {
    let golden: Value = serde_json::from_str(GOLDEN).expect("golden journal fixture");
    let support = golden_record(&golden["records"][0], SUPPORT);
    let ancestor = ancestor_variant(golden_record(&golden["records"][1], ANCESTOR));
    let contradiction = evidence_variant(&support, CONTRADICTION, "evidence-counterexample", "8");
    let ancestor_evidence = ancestor_evidence(&support);
    let unrelated = evidence_variant(&support, "evr-0004", "evidence-unrelated", "a");
    let root = claim_variant(&ancestor);
    let ancestor_batch = append(
        state,
        "provenance-ancestor",
        &[&support, &ancestor_evidence, &ancestor],
    );
    let root_batch = append(
        state,
        "provenance-child",
        &[&contradiction, &unrelated, &root],
    );
    assert_ne!(root_batch, ancestor_batch);
    json!({
        "api_version": "forgeos.governance-claim-provenance/v1",
        "kind": "GovernanceClaimProvenance",
        "interpretation": "recorded_provenance_only_no_truth_or_authority",
        "provenance": {
            "v": 1,
            "claim_record_id": ROOT,
            "claims": [claim_row(&ancestor, &ancestor_batch), claim_row(&root, &root_batch)],
            "evidence": [evidence_row(&support), evidence_row(&contradiction), evidence_row(&ancestor_evidence)],
            "edges": [
                edge(ANCESTOR, "supporting_evidence", SUPPORT),
                edge(ANCESTOR, "supporting_evidence", ANCESTOR_EVIDENCE),
                edge(ROOT, "contradicting_evidence", CONTRADICTION),
                edge(ROOT, "derived_from_claim", ANCESTOR),
                edge(ROOT, "supporting_evidence", SUPPORT),
            ],
        },
    })
}

fn golden_record(entry: &Value, record_id: &str) -> GovernanceRecord {
    let canonical = entry["expected"]["canonical_record_json"]
        .as_str()
        .expect("canonical golden record");
    let record = decode_canonical_record(canonical.as_bytes()).expect("decode golden record");
    assert_eq!(record.metadata().record_id, record_id);
    record
}

fn ancestor_variant(mut record: GovernanceRecord) -> GovernanceRecord {
    let GovernanceRecord::Claim(claim) = &mut record else {
        panic!("expected ancestor KnowledgeClaim fixture");
    };
    claim
        .spec
        .supporting_evidence_record_ids
        .push(ANCESTOR_EVIDENCE.into());
    reseal(&mut record);
    record
}

fn ancestor_evidence(template: &GovernanceRecord) -> GovernanceRecord {
    let mut record = evidence_variant(template, ANCESTOR_EVIDENCE, "evidence-ancestor", "c");
    let GovernanceRecord::Evidence(evidence) = &mut record else {
        panic!("expected ancestor EvidenceRecord fixture");
    };
    evidence.spec.evidence_type = EvidenceType::RepoLocator;
    evidence.spec.locator.locator_type = LocatorType::Repo;
    evidence.spec.locator.exit_code = None;
    evidence.spec.locator.line_start = Some(2);
    evidence.spec.locator.line_end = Some(7);
    reseal(&mut record);
    record
}

fn claim_variant(ancestor: &GovernanceRecord) -> GovernanceRecord {
    let mut record = ancestor.clone();
    let GovernanceRecord::Claim(claim) = &mut record else {
        panic!("expected KnowledgeClaim fixture");
    };
    claim.metadata.record_id = ROOT.into();
    claim.metadata.aggregate_id = "claim-provenance-root".into();
    claim.metadata.source_tree_sha256 = "d".repeat(64);
    claim.spec.reasoning = PRIVATE_REASONING.into();
    claim.spec.supporting_evidence_record_ids = vec![SUPPORT.into()];
    claim.spec.contradicting_evidence_record_ids = vec![CONTRADICTION.into()];
    claim.spec.derived_from_claim_record_ids = vec![ANCESTOR.into()];
    reseal(&mut record);
    record
}

fn evidence_variant(
    template: &GovernanceRecord,
    id: &str,
    aggregate: &str,
    digest_digit: &str,
) -> GovernanceRecord {
    let mut record = template.clone();
    let GovernanceRecord::Evidence(evidence) = &mut record else {
        panic!("expected EvidenceRecord fixture");
    };
    evidence.metadata.record_id = id.into();
    evidence.metadata.aggregate_id = aggregate.into();
    evidence.spec.locator.locator_ref = PRIVATE_LOCATOR.into();
    evidence.spec.locator.content_sha256 = digest_digit.repeat(64);
    evidence.spec.source_snapshot.snapshot_sha256 = "9".repeat(64);
    reseal(&mut record);
    record
}

fn reseal(record: &mut GovernanceRecord) {
    let digest = record.expected_sha256().expect("canonical fixture digest");
    match record {
        GovernanceRecord::Claim(claim) => claim.integrity.canonical_sha256 = digest,
        GovernanceRecord::Evidence(evidence) => evidence.integrity.canonical_sha256 = digest,
    }
    record.validate().expect("strict resealed fixture");
}

fn claim_row(record: &GovernanceRecord, batch: &str) -> Value {
    let GovernanceRecord::Claim(claim) = record else {
        panic!("expected claim");
    };
    json!({
        "record_id": claim.metadata.record_id,
        "aggregate_id": claim.metadata.aggregate_id,
        "sequence": claim.metadata.sequence,
        "claim_type": claim.spec.claim_type,
        "canonical_sha256": claim.integrity.canonical_sha256,
        "source_tree_sha256": claim.metadata.source_tree_sha256,
        "batch_id": batch,
    })
}

fn evidence_row(record: &GovernanceRecord) -> Value {
    let GovernanceRecord::Evidence(evidence) = record else {
        panic!("expected evidence");
    };
    json!({
        "record_id": evidence.metadata.record_id,
        "evidence_type": evidence.spec.evidence_type,
        "canonical_sha256": evidence.integrity.canonical_sha256,
        "source_content_sha256": evidence.spec.locator.content_sha256,
        "source_snapshot_sha256": evidence.spec.source_snapshot.snapshot_sha256,
    })
}

fn edge(from: &str, kind: &str, to: &str) -> Value {
    json!({"from_claim_record_id": from, "kind": kind, "to_record_id": to})
}

fn append(state: &Path, key: &str, records: &[&GovernanceRecord]) -> String {
    let canonical: Vec<_> = records
        .iter()
        .map(|record| record.canonical_record_json().expect("canonical record"))
        .collect();
    let mut child = journal(state)
        .args([
            "--idempotency-key",
            key,
            "governance",
            "journal",
            "append",
            "--file",
            "-",
        ])
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .expect("spawn product append");
    child
        .stdin
        .take()
        .expect("piped append")
        .write_all(format!("[{}]", canonical.join(",")).as_bytes())
        .expect("feed exact native append bytes");
    let output = child.wait_with_output().expect("wait for product append");
    let value = success_json(&output);
    assert_eq!(value["disposition"], "stored");
    assert_eq!(value["record_count"], json!(records.len()));
    value["batch_id"]
        .as_str()
        .expect("stored batch id")
        .to_owned()
}

fn journal(state: &Path) -> Command {
    let mut command = Command::new(env!("CARGO_BIN_EXE_forge-runtime"));
    command
        .env_clear()
        .args(["--state-dir", path_text(state), "--json"]);
    command
}

fn provenance(state: &Path, arguments: &[&str]) -> Output {
    journal(state)
        .args(["governance", "journal", "provenance"])
        .args(arguments)
        .output()
        .expect("invoke product provenance")
}

fn success_json(output: &Output) -> Value {
    assert!(
        output.status.success(),
        "product command failed: {}",
        String::from_utf8_lossy(&output.stderr)
    );
    serde_json::from_slice(&output.stdout).expect("valid JSON output")
}

fn assert_failure(output: &Output) {
    assert!(!output.status.success(), "must reject provenance request");
    assert!(output.stdout.is_empty(), "must not emit partial provenance");
    assert!(!output.stderr.is_empty(), "failure must be observable");
}

fn private_state() -> TempDir {
    let state = TempDir::new().expect("isolated state");
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;

        fs::set_permissions(state.path(), fs::Permissions::from_mode(0o700))
            .expect("private state directory");
    }
    state
}

fn path_text(path: &Path) -> &str {
    path.to_str().expect("fixture paths are UTF-8")
}

fn checkpoint(state: &Path) {
    let connection = Connection::open(state.join("hub.sqlite3")).expect("open SQLite fixture");
    let result: (i64, i64, i64) = connection
        .query_row("PRAGMA wal_checkpoint(TRUNCATE)", [], |row| {
            Ok((row.get(0)?, row.get(1)?, row.get(2)?))
        })
        .expect("checkpoint SQLite fixture");
    assert_eq!(result, (0, 0, 0), "test requires a clean checkpoint");
}

#[derive(Debug, PartialEq, Eq)]
struct StateImage {
    directory_modified: SystemTime,
    leaves: BTreeMap<OsString, (u64, SystemTime, String)>,
}

fn state_image(state: &Path) -> StateImage {
    let directory_modified = fs::metadata(state)
        .and_then(|value| value.modified())
        .expect("state-directory mtime");
    let leaves = fs::read_dir(state)
        .expect("state leaves")
        .map(|entry| {
            let entry = entry.expect("state leaf");
            let metadata = entry.metadata().expect("state leaf metadata");
            assert!(metadata.is_file(), "only regular state leaves expected");
            let raw = fs::read(entry.path()).expect("state leaf bytes");
            (
                entry.file_name(),
                (
                    metadata.len(),
                    metadata.modified().expect("state leaf mtime"),
                    format!("{:x}", Sha256::digest(raw)),
                ),
            )
        })
        .collect();
    StateImage {
        directory_modified,
        leaves,
    }
}
