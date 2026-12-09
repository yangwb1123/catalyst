use super::*;

#[test]
fn foreign_owner_project_or_changed_conversation_ownership_is_hidden() {
    let fixture = Fixture::new();
    fixture.prepare(&fixture.request);
    for field in 0..4 {
        let mut selection = fixture.selection();
        match field {
            0 => selection.owner.issuer.push('!'),
            1 => selection.owner.subject.push('!'),
            2 => selection.owner.tenant_id.push('!'),
            _ => selection.project_id = fixture.other_project(),
        }
        assert!(matches!(
            fixture.store.explain_local_intent(&selection),
            Err(RunStoreError::NotFound { .. })
        ));
    }
    let connection = fixture.store.connect().unwrap();
    connection
        .pragma_update(None, "foreign_keys", false)
        .unwrap();
    connection
        .execute("UPDATE conversation_owners SET subject='other-owner'", [])
        .unwrap();
    assert!(matches!(
        fixture.store.explain_local_intent(&fixture.selection()),
        Err(RunStoreError::NotFound { .. })
    ));
}

#[test]
fn full_inspection_rejects_bad_middle_events_and_cursor_behind_valid_latest_metadata() {
    for mutation in [
        "UPDATE run_events SET event_json=json_set(event_json,'$.turn',99) WHERE seq=3",
        "UPDATE runs SET cursor_json='{}'",
        "UPDATE runs SET journal_bytes=journal_bytes+1",
    ] {
        let fixture = Fixture::new();
        let run_id = fixture.prepare(&fixture.request);
        fixture.finish(
            &run_id,
            RunOutcome::Completed {
                answer: "answer".into(),
            },
        );
        fixture
            .store
            .connect()
            .unwrap()
            .execute(mutation, [])
            .unwrap();
        assert!(
            fixture
                .store
                .observe_local_intent(&fixture.selection())
                .is_ok(),
            "{mutation}"
        );
        assert!(
            matches!(
                fixture.store.explain_local_intent(&fixture.selection()),
                Err(RunStoreError::Corrupt { .. })
            ),
            "{mutation}"
        );
    }
}

#[test]
fn explanation_rejects_corrupt_source_binding_seed_and_cancellation_receipt() {
    for mutation in [
        "UPDATE pending_run_intent_events SET subject='foreign'",
        "UPDATE intent_run_bindings SET prepared_at_ms=0",
        "UPDATE runs SET execution_json=json_set(execution_json,'$.system_prompt','tampered')",
        "UPDATE run_events SET event_json=json_set(event_json,'$.prompt','tampered') WHERE seq=1",
        "UPDATE local_intent_cancellations SET cancelled_at_ms=cancelled_at_ms+1",
    ] {
        let fixture = Fixture::new();
        fixture.prepare(&fixture.request);
        fixture
            .store
            .cancel_local_intent(&fixture.selection())
            .unwrap();
        let connection = fixture.store.connect().unwrap();
        connection
            .pragma_update(None, "foreign_keys", false)
            .unwrap();
        connection.execute(mutation, []).unwrap();
        assert!(
            matches!(
                fixture.store.explain_local_intent(&fixture.selection()),
                Err(RunStoreError::Corrupt { .. })
            ),
            "{mutation}"
        );
    }
}

#[test]
fn an_unexpected_branch_lineage_is_rejected_without_inspecting_a_parent() {
    let fixture = Fixture::new();
    let run_id = fixture.prepare(&fixture.request);
    let connection = fixture.store.connect().unwrap();
    connection
        .pragma_update(None, "foreign_keys", false)
        .unwrap();
    connection
        .execute(
            "INSERT INTO run_lineages VALUES (?1,1,'branch','root_input',
        'missing-parent',1,zeroblob(32),zeroblob(32),0)",
            [&run_id],
        )
        .unwrap();
    let error = fixture
        .store
        .explain_local_intent(&fixture.selection())
        .unwrap_err();
    assert!(
        matches!(error, RunStoreError::Corrupt { message } if message.contains("branch lineage"))
    );
}

#[test]
fn cancelled_bound_runs_still_require_a_valid_full_cursor() {
    let fixture = Fixture::new();
    fixture.prepare(&fixture.request);
    fixture
        .store
        .cancel_local_intent(&fixture.selection())
        .unwrap();
    fixture
        .store
        .connect()
        .unwrap()
        .execute("UPDATE runs SET cursor_json='{}'", [])
        .unwrap();
    assert!(
        fixture
            .store
            .observe_local_intent(&fixture.selection())
            .is_ok()
    );
    assert!(matches!(
        fixture.store.explain_local_intent(&fixture.selection()),
        Err(RunStoreError::Corrupt { .. })
    ));
}
