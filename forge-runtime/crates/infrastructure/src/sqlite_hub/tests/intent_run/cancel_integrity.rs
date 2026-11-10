use super::*;

#[test]
fn cancellation_replay_and_prepare_reject_tampered_receipt() {
    for mutation in [
        "issuer='foreign'",
        "subject='foreign'",
        "tenant_id='foreign'",
        "project_id='foreign'",
        "run_id=NULL",
        "cancelled_at_ms=cancelled_at_ms+1",
    ] {
        let fixture = Fixture::new();
        fixture.store.prepare_intent_run(&fixture.request).unwrap();
        fixture
            .store
            .cancel_local_intent(&selection(&fixture.request))
            .unwrap();
        let connection = fixture.store.connect().unwrap();
        connection
            .pragma_update(None, "foreign_keys", false)
            .unwrap();
        connection
            .execute(
                &format!("UPDATE local_intent_cancellations SET {mutation}"),
                [],
            )
            .unwrap();
        for result in [
            fixture
                .store
                .cancel_local_intent(&selection(&fixture.request))
                .map(|_| ()),
            fixture
                .store
                .prepare_intent_run(&fixture.request)
                .map(|_| ()),
        ] {
            assert!(
                matches!(result, Err(RunStoreError::Corrupt { .. })),
                "mutation {mutation}"
            );
        }
    }
}

#[test]
fn cancellation_rejects_corrupt_source_binding_and_run_execution() {
    for sql in [
        "UPDATE pending_run_intent_events SET subject='foreign'",
        "UPDATE project_execution_consent_events SET subject='foreign' WHERE event_sequence=1",
        "UPDATE intent_run_bindings SET prepared_at_ms=0",
        "UPDATE intent_run_bindings SET profile_sha256=zeroblob(32)",
        "UPDATE runs SET idempotency_key='unrelated'",
        "UPDATE runs SET execution_json=json_set(execution_json,'$.system_prompt','tampered')",
    ] {
        let fixture = Fixture::new();
        fixture.store.prepare_intent_run(&fixture.request).unwrap();
        let connection = fixture.store.connect().unwrap();
        connection
            .pragma_update(None, "foreign_keys", false)
            .unwrap();
        connection.execute(sql, []).unwrap();
        assert!(
            matches!(
                fixture
                    .store
                    .cancel_local_intent(&selection(&fixture.request)),
                Err(RunStoreError::Corrupt { .. })
            ),
            "mutation {sql}"
        );
        assert_eq!(fixture.count("local_intent_cancellations"), 0);
        assert_eq!(fixture.count("run_events"), 2);
    }
}

#[test]
fn cancelled_unprepared_receipt_cannot_hide_an_orphan_run() {
    let fixture = Fixture::new();
    let prepared = fixture.store.prepare_intent_run(&fixture.request).unwrap();
    let connection = fixture.store.connect().unwrap();
    connection
        .execute("DELETE FROM intent_run_bindings", [])
        .unwrap();
    assert!(matches!(
        fixture
            .store
            .cancel_local_intent(&selection(&fixture.request)),
        Err(RunStoreError::Corrupt { .. })
    ));
    assert_eq!(fixture.count("local_intent_cancellations"), 0);
    assert_eq!(
        fixture
            .store
            .inspect_run(&prepared.result.run.run_id)
            .unwrap()
            .events
            .len(),
        2
    );
}

#[test]
fn cancellation_replay_rejects_missing_or_changed_terminal_event() {
    for sql in [
        "DELETE FROM run_events WHERE seq=3",
        "UPDATE run_events SET event_json=json_set(event_json,'$.emitted_at_ms',0) WHERE seq=3",
    ] {
        let fixture = Fixture::new();
        fixture.store.prepare_intent_run(&fixture.request).unwrap();
        fixture
            .store
            .cancel_local_intent(&selection(&fixture.request))
            .unwrap();
        fixture.store.connect().unwrap().execute(sql, []).unwrap();
        assert!(matches!(
            fixture
                .store
                .cancel_local_intent(&selection(&fixture.request)),
            Err(RunStoreError::Corrupt { .. })
        ));
        assert_eq!(fixture.count("local_intent_cancellations"), 1);
    }
}
