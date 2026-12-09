use std::{collections::BTreeMap, ffi::OsString, fs, path::Path};

use crate::runtime_domain::governance_contract::{GovernanceRecord, KnowledgeClaim};
use crate::runtime_domain::{
    AppendGovernanceRecordBatch, GovernanceClaimProvenance, GovernanceClaimProvenanceStore,
    GovernanceProvenanceEdgeKind, GovernanceRecordJournalStore, HubStoreError,
};

use super::fixtures::{
    StoreFixture, checkpoint, claim_successor, claim_variant, golden_records, request, reseal,
    rewrite_record_batch,
};

#[test]
fn exact_historical_claim_provenance_keeps_ancestry_and_evidence_polarity() {
    let fixture = StoreFixture::new();
    let (_, _, root) = seed(&fixture);
    let original = read(&fixture, "kcr-provenance-root");
    let next = claim_successor(&root, "kcr-provenance-next", Vec::new());
    append(&fixture, &[next], "provenance-successor", 500);
    checkpoint(&fixture.path);
    let before = file_snapshot(&fixture.path);
    let historical = read(&fixture, "kcr-provenance-root");
    assert_eq!(historical, original);
    assert_history_inventory(&historical);
    let latest = read(&fixture, "kcr-provenance-next");
    assert_eq!(latest.claims.len(), 1, "supersession is not provenance");
    assert_eq!(latest.claims[0].sequence, 2);
    assert!(
        latest
            .edges
            .iter()
            .all(|edge| edge.kind == GovernanceProvenanceEdgeKind::SupportingEvidence)
    );
    assert_metadata_only(&historical);
    assert_eq!(file_snapshot(&fixture.path), before);
}

fn assert_history_inventory(historical: &GovernanceClaimProvenance) {
    use GovernanceProvenanceEdgeKind::{
        ContradictingEvidence, DerivedFromClaim, SupportingEvidence,
    };

    assert_eq!(
        historical
            .claims
            .iter()
            .map(|claim| claim.record_id.as_str())
            .collect::<Vec<_>>(),
        ["kcr-0001", "kcr-provenance-middle", "kcr-provenance-root"]
    );
    assert_eq!(
        historical
            .evidence
            .iter()
            .map(|evidence| evidence.record_id.as_str())
            .collect::<Vec<_>>(),
        ["evr-0001", "evr-provenance-counter"]
    );
    assert_link(
        historical,
        "kcr-provenance-root",
        DerivedFromClaim,
        "kcr-provenance-middle",
    );
    assert_link(
        historical,
        "kcr-provenance-middle",
        DerivedFromClaim,
        "kcr-0001",
    );
    assert_link(
        historical,
        "kcr-provenance-middle",
        ContradictingEvidence,
        "evr-provenance-counter",
    );
    assert_link(historical, "kcr-0001", SupportingEvidence, "evr-0001");
}

fn assert_metadata_only(historical: &GovernanceClaimProvenance) {
    let encoded = serde_json::to_string(historical).expect("metadata-only serialization");
    for hidden in [
        "locator_ref",
        "source_revision",
        "object_value",
        "reasoning",
        "canonical_record_json",
    ] {
        assert!(!encoded.contains(hidden), "provenance exposed {hidden}");
    }
}

#[test]
fn rejects_corrupt_transitive_evidence_without_writing() {
    let fixture = StoreFixture::new();
    seed(&fixture);
    fixture
        .connection()
        .execute(
            "UPDATE governance_records SET canonical_record_blob=zeroblob(canonical_record_bytes)
             WHERE record_id='evr-provenance-counter'",
            [],
        )
        .expect("corrupt ancestor's separate evidence batch");
    rejects_without_changes(&fixture, "kcr-provenance-root", |error| {
        matches!(error, HubStoreError::Corrupt { .. })
    });
}

#[test]
fn physical_payload_preflight_rejects_a_false_small_declaration_without_revealing_content() {
    for (expression, diagnostic) in [
        ("zeroblob(131073)", "physical canonical record BLOB exceeds"),
        ("zeroblob(2)", "BLOB length differs from declared length"),
        ("'not binary'", "stored canonical record is not a BLOB"),
    ] {
        let fixture = StoreFixture::new();
        seed(&fixture);
        // Corrupt a separate ancestor EvidenceRecord without changing V36
        // schema or its stored batch headers; its row claims only one byte.
        fixture
            .connection()
            .execute_batch(&format!(
                "PRAGMA ignore_check_constraints=ON;
                 UPDATE governance_records SET canonical_record_blob={expression},
                   canonical_record_bytes=1 WHERE record_id='evr-provenance-counter';"
            ))
            .expect("inject physical-size corruption without changing schema");
        rejects_without_changes(
            &fixture,
            "kcr-provenance-root",
            |error| matches!(error, HubStoreError::Corrupt { message } if message.contains(diagnostic)),
        );
    }
}

#[test]
fn physical_payload_preflight_measures_the_entire_owning_batch() {
    let fixture = StoreFixture::new();
    let mut evidence = golden_records().remove(0);
    let mut records = vec![evidence.clone()];
    for index in 2..=9 {
        let GovernanceRecord::Evidence(value) = &mut evidence else {
            panic!("evidence fixture expected");
        };
        value.metadata.record_id = format!("evr-payload-{index}");
        value.metadata.aggregate_id = format!("evidence-payload-{index}");
        reseal(&mut evidence);
        records.push(evidence.clone());
    }
    let owning = append(&fixture, &records, "provenance-payload", 100);
    append(
        &fixture,
        &golden_records()[1..],
        "provenance-payload-claim",
        200,
    );
    let writer = fixture.connection();
    writer
        .execute_batch("PRAGMA ignore_check_constraints=ON")
        .expect("allow corrupted test payload lengths");
    writer
        .execute(
            "UPDATE governance_records SET canonical_record_blob=zeroblob(131072),
             canonical_record_bytes=131072 WHERE batch_id=?1",
            [&owning.batch_id],
        )
        .expect("inject individually bounded but cumulatively oversized payloads");
    drop(writer);
    rejects_without_changes(
        &fixture,
        "kcr-0001",
        |error| matches!(error, HubStoreError::Corrupt { message } if message.contains("batch exceeds physical bounds")),
    );
}

#[test]
fn coherent_ancestry_rewrites_with_missing_or_wrong_kind_targets_fail_closed() {
    for target in ["kcr-entirely-missing", "evr-0001"] {
        let fixture = StoreFixture::new();
        let (prior, mut intermediate, _) = seed(&fixture);
        claim_mut(&mut intermediate)
            .spec
            .derived_from_claim_record_ids = vec![target.into()];
        reseal(&mut intermediate);
        let replacement = request(
            std::slice::from_ref(&intermediate),
            "provenance-middle",
            300,
        );
        rewrite_record_batch(&fixture, &intermediate, &prior, &replacement);
        rejects_without_changes(&fixture, "kcr-provenance-root", |error| {
            matches!(error, HubStoreError::Corrupt { .. })
        });
    }
}

#[test]
fn legal_cross_project_scope_or_future_declarations_are_outside_read_profile() {
    for dimension in ["project", "scope", "time"] {
        let fixture = StoreFixture::new();
        let mut counter = counter_evidence();
        let GovernanceRecord::Evidence(evidence) = &mut counter else {
            panic!("evidence fixture expected");
        };
        match dimension {
            "project" => evidence.metadata.project_id = "other-project".into(),
            "scope" => evidence.metadata.scope = "other-scope".into(),
            _ => evidence.metadata.created_at_unix_ms = i64::MAX,
        }
        reseal(&mut counter);
        seed_with_counter(&fixture, counter);
        rejects_without_changes(
            &fixture,
            "kcr-provenance-root",
            |error| matches!(error, HubStoreError::Conflict { message, .. } if message.contains("exact project, scope or time")),
        );
    }
}

#[test]
fn validates_request_and_does_not_create_or_read_live_wal() {
    let fixture = StoreFixture::new();
    seed(&fixture);
    rejects_without_changes(&fixture, "missing", |error| {
        matches!(error, HubStoreError::NotFound { .. })
    });
    rejects_without_changes(&fixture, "evr-0001", |error| {
        matches!(error, HubStoreError::Conflict { .. })
    });
    rejects_without_changes(&fixture, "invalid record id", |error| {
        matches!(error, HubStoreError::Conflict { .. })
    });
    let writer = fixture.connection();
    writer
        .execute_batch("PRAGMA wal_autocheckpoint=0; CREATE TABLE proof_live_only(v TEXT)")
        .expect("write live-WAL fixture");
    let before = file_snapshot(&fixture.path);
    let error = fixture
        .store
        .inspect_governance_claim_provenance("kcr-provenance-root")
        .expect_err("refuse live WAL rather than serve stale provenance");
    assert!(matches!(error, HubStoreError::Unavailable { .. }));
    assert_eq!(file_snapshot(&fixture.path), before);
}

#[test]
fn an_existing_handle_does_not_recreate_a_missing_or_follow_a_symlinked_checkpoint() {
    let fixture = StoreFixture::new();
    let retained = fixture.path.with_file_name("retained.sqlite3");
    fs::rename(&fixture.path, &retained).expect("move checkpoint fixture aside");
    let before = file_snapshot(&fixture.path);
    let error = fixture
        .store
        .inspect_governance_claim_provenance("exact-id")
        .expect_err("query must not recreate a missing database");
    assert!(matches!(error, HubStoreError::Unavailable { .. }));
    assert_eq!(file_snapshot(&fixture.path), before);
    assert!(!fixture.path.exists());

    #[cfg(unix)]
    {
        std::os::unix::fs::symlink(&retained, &fixture.path).expect("symlink fixture");
        let error = fixture
            .store
            .inspect_governance_claim_provenance("exact-id")
            .expect_err("query must not follow a replaced checkpoint");
        assert!(matches!(error, HubStoreError::Unavailable { .. }));
        assert!(fixture.path.is_symlink());
        assert_eq!(
            fs::read(&retained).expect("retained database"),
            before[retained.file_name().expect("name")].1
        );
    }
}

fn read(fixture: &StoreFixture, id: &str) -> GovernanceClaimProvenance {
    fixture
        .store
        .inspect_governance_claim_provenance(id)
        .expect("exact provenance")
}

fn assert_link(
    graph: &GovernanceClaimProvenance,
    from: &str,
    kind: GovernanceProvenanceEdgeKind,
    to: &str,
) {
    assert!(graph.edges.iter().any(|edge| {
        edge.from_claim_record_id == from && edge.kind == kind && edge.to_record_id == to
    }));
}

fn rejects_without_changes(
    fixture: &StoreFixture,
    id: &str,
    predicate: impl FnOnce(&HubStoreError) -> bool,
) {
    checkpoint(&fixture.path);
    let before = file_snapshot(&fixture.path);
    let error = fixture
        .store
        .inspect_governance_claim_provenance(id)
        .expect_err("provenance rejected");
    assert!(predicate(&error), "{error:?}");
    assert_eq!(file_snapshot(&fixture.path), before);
}

fn seed(
    fixture: &StoreFixture,
) -> (
    AppendGovernanceRecordBatch,
    GovernanceRecord,
    GovernanceRecord,
) {
    seed_with_counter(fixture, counter_evidence())
}

fn seed_with_counter(
    fixture: &StoreFixture,
    counter: GovernanceRecord,
) -> (
    AppendGovernanceRecordBatch,
    GovernanceRecord,
    GovernanceRecord,
) {
    let records = golden_records();
    append(fixture, &records[..1], "provenance-support", 100);
    append(fixture, &[counter], "provenance-counter", 150);
    append(fixture, &records[1..], "provenance-leaf", 200);
    let mut intermediate = claim_variant(
        &records[1],
        "kcr-provenance-middle",
        "claim-provenance-middle",
        vec!["kcr-0001".into()],
    );
    claim_mut(&mut intermediate)
        .spec
        .contradicting_evidence_record_ids = vec!["evr-provenance-counter".into()];
    reseal(&mut intermediate);
    let stored = append(
        fixture,
        std::slice::from_ref(&intermediate),
        "provenance-middle",
        300,
    );
    let root = claim_variant(
        &records[1],
        "kcr-provenance-root",
        "claim-provenance-root",
        vec!["kcr-provenance-middle".into()],
    );
    append(fixture, std::slice::from_ref(&root), "provenance-root", 400);
    checkpoint(&fixture.path);
    (stored, intermediate, root)
}

fn append(
    fixture: &StoreFixture,
    records: &[GovernanceRecord],
    key: &str,
    time: u64,
) -> AppendGovernanceRecordBatch {
    let batch = request(records, key, time);
    fixture
        .store
        .append_governance_record_batch(&batch)
        .expect("append fixture");
    batch
}

fn counter_evidence() -> GovernanceRecord {
    let mut record = golden_records().remove(0);
    let GovernanceRecord::Evidence(evidence) = &mut record else {
        panic!("evidence fixture expected");
    };
    evidence.metadata.record_id = "evr-provenance-counter".into();
    evidence.metadata.aggregate_id = "evidence-provenance-counter".into();
    reseal(&mut record);
    record
}

fn claim_mut(record: &mut GovernanceRecord) -> &mut KnowledgeClaim {
    let GovernanceRecord::Claim(claim) = record else {
        panic!("claim fixture expected");
    };
    claim
}

fn file_snapshot(database: &Path) -> BTreeMap<OsString, (u32, Vec<u8>)> {
    fs::read_dir(database.parent().expect("fixture root"))
        .expect("fixture entries")
        .map(|entry| {
            let entry = entry.expect("fixture state entry");
            let permissions = entry.metadata().expect("fixture permissions").permissions();
            (
                entry.file_name(),
                (
                    mode(&permissions),
                    fs::read(entry.path()).expect("fixture state bytes"),
                ),
            )
        })
        .collect()
}

#[cfg(unix)]
fn mode(permissions: &fs::Permissions) -> u32 {
    use std::os::unix::fs::PermissionsExt;
    permissions.mode()
}

#[cfg(not(unix))]
fn mode(permissions: &fs::Permissions) -> u32 {
    u32::from(permissions.readonly())
}
