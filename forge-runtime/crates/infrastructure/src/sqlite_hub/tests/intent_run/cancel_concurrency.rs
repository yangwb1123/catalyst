use super::*;

#[test]
fn cancellation_cannot_pass_an_execution_owner_and_stale_resume_cannot_append() {
    let fixture = Fixture::new();
    let prepared = fixture.store.prepare_intent_run(&fixture.request).unwrap();
    let guard = fixture.store.try_acquire_run_execution_guard().unwrap();
    let store = fixture.store.clone();
    let selected = selection(&fixture.request);
    let contender = std::thread::spawn(move || store.cancel_local_intent(&selected));
    assert!(matches!(
        contender.join().unwrap(),
        Err(RunStoreError::Conflict { .. })
    ));
    assert_eq!(fixture.count("local_intent_cancellations"), 0);
    assert_eq!(fixture.count("run_events"), 2);
    drop(guard);
    fixture
        .store
        .cancel_local_intent(&selection(&fixture.request))
        .unwrap();
    let _resume_guard = fixture.store.try_acquire_run_execution_guard().unwrap();
    assert!(matches!(
        fixture
            .store
            .inspect_run(&prepared.result.run.run_id)
            .unwrap()
            .recovery
            .state,
        RunRecoveryState::Terminal {
            outcome: RunOutcome::Cancelled
        }
    ));
    assert!(matches!(
        fixture.store.append_event(&event(
            &prepared.result.run,
            3,
            RuntimeEventKind::TurnStarted { turn: 1 }
        )),
        Err(RunStoreError::Conflict { .. })
    ));
    assert_eq!(fixture.count("run_events"), 3);
}

#[test]
fn concurrent_prepare_and_cancel_leave_only_unprepared_cancel_or_cancelled_bound_run() {
    let fixture = Fixture::new();
    let barrier = std::sync::Arc::new(std::sync::Barrier::new(2));
    let prepare = {
        let store = fixture.store.clone();
        let request = fixture.request.clone();
        let barrier = barrier.clone();
        std::thread::spawn(move || {
            barrier.wait();
            store.prepare_intent_run(&request)
        })
    };
    let cancel = {
        let store = fixture.store.clone();
        let selected = selection(&fixture.request);
        std::thread::spawn(move || {
            barrier.wait();
            store.cancel_local_intent(&selected)
        })
    };
    let prepared = prepare.join().unwrap();
    let cancelled = cancel
        .join()
        .unwrap()
        .expect("cancel wins or follows preparation");
    assert_race_outcome(&fixture, prepared, &cancelled);
    assert_eq!(fixture.count("local_intent_cancellations"), 1);
    assert_eq!(fixture.count("prompts"), 1);
}

fn assert_race_outcome(
    fixture: &Fixture,
    prepared: Result<PreparedIntentRun, RunStoreError>,
    cancelled: &LocalIntentCancellation,
) {
    match prepared {
        Ok(prepared) => {
            assert_eq!(
                cancelled.run_id.as_deref(),
                Some(prepared.result.run.run_id.as_str())
            );
            assert_eq!(fixture.count("runs"), 1);
            assert_eq!(fixture.count("intent_run_bindings"), 1);
            assert_eq!(fixture.count("run_events"), 3);
            assert!(matches!(
                fixture
                    .store
                    .inspect_run(&prepared.result.run.run_id)
                    .unwrap()
                    .recovery
                    .state,
                RunRecoveryState::Terminal {
                    outcome: RunOutcome::Cancelled
                }
            ));
        }
        Err(RunStoreError::Conflict { .. }) => {
            assert!(cancelled.run_id.is_none());
            assert_eq!(fixture.count("runs"), 0);
            assert_eq!(fixture.count("intent_run_bindings"), 0);
            assert_eq!(fixture.count("run_events"), 0);
        }
        Err(error) => panic!("unexpected preparation error: {error}"),
    }
}

#[test]
fn competing_cancellations_never_append_twice_and_busy_operation_can_replay() {
    let fixture = Fixture::new();
    fixture.store.prepare_intent_run(&fixture.request).unwrap();
    let barrier = std::sync::Arc::new(std::sync::Barrier::new(2));
    let workers: Vec<_> = (0..2)
        .map(|_| {
            let store = fixture.store.clone();
            let selected = selection(&fixture.request);
            let barrier = barrier.clone();
            std::thread::spawn(move || {
                barrier.wait();
                store.cancel_local_intent(&selected)
            })
        })
        .collect();
    let results: Vec<_> = workers
        .into_iter()
        .map(|worker| worker.join().unwrap())
        .collect();
    assert_eq!(
        results
            .iter()
            .filter(|result| matches!(result,
        Ok(value) if value.disposition == LocalIntentCancellationDisposition::Cancelled))
            .count(),
        1
    );
    for result in results {
        assert!(matches!(
            result,
            Ok(_) | Err(RunStoreError::Conflict { .. })
        ));
    }
    let replay = fixture
        .store
        .cancel_local_intent(&selection(&fixture.request))
        .unwrap();
    assert_eq!(
        replay.disposition,
        LocalIntentCancellationDisposition::Replayed
    );
    assert_eq!(fixture.count("local_intent_cancellations"), 1);
    assert_eq!(fixture.count("run_events"), 3);
}
