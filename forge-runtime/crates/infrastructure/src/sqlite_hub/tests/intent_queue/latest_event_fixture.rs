use crate::runtime_domain::{
    IntentRunStore, LocalIntentDiagnosis, LocalIntentPreparation, PrepareIntentRun, RunOutcome,
    RunStore, RuntimeEvent, RuntimeEventKind,
};
use crate::sqlite_hub::{SqliteHubStore, intent_run::explanation::explain_with_hook, rows};

use super::super::{Fixture, select};

pub(super) fn progressed_run(
    fixture: &Fixture,
    request: &PrepareIntentRun,
    bytes: usize,
    terminal: bool,
) -> String {
    let run_id = fixture.prepare(request);
    let run = fixture.store.inspect_run(&run_id).unwrap().run;
    let mut event = RuntimeEvent {
        v: 1,
        session_id: run.conversation_id,
        run_id: run_id.clone(),
        seq: 3,
        emitted_at_ms: run.created_at_ms,
        kind: RuntimeEventKind::TurnStarted { turn: 1 },
    };
    fixture.store.append_event(&event).unwrap();
    event.seq = if terminal { 5 } else { 4 };
    event.kind = latest_kind(String::new(), terminal);
    let overhead = serde_json::to_vec(&event).unwrap().len();
    let payload = "x".repeat(bytes.checked_sub(overhead).unwrap());
    event.kind = latest_kind(payload.clone(), terminal);
    assert_eq!(serde_json::to_vec(&event).unwrap().len(), bytes);
    if terminal {
        let mut preceding = event.clone();
        preceding.seq = 4;
        preceding.kind = RuntimeEventKind::RuntimeError {
            code: "large-event".into(),
            message: payload,
        };
        fixture.store.append_event(&preceding).unwrap();
    }
    fixture.store.append_event(&event).unwrap();
    let inspection = fixture.store.inspect_run(&run_id).unwrap();
    assert_eq!(inspection.events.last(), Some(&event));
    run_id
}

fn latest_kind(payload: String, terminal: bool) -> RuntimeEventKind {
    if terminal {
        RuntimeEventKind::RunFinished {
            outcome: RunOutcome::Failed {
                code: "large-event".into(),
                message: payload,
            },
        }
    } else {
        RuntimeEventKind::AssistantDelta { delta: payload }
    }
}

pub(super) fn assert_observable_read_only(fixture: &Fixture, run_id: &str, terminal: bool) {
    let before = fixture.store.inspect_run(run_id).unwrap();
    let store =
        SqliteHubStore::open_existing_current_live_read_only(&fixture.store.database_path).unwrap();
    let summary = store.observe_local_intent(&fixture.selection()).unwrap();
    assert_eq!(summary.preparation, LocalIntentPreparation::Prepared);
    assert_eq!(summary.run.as_ref().unwrap().run_id, run_id);
    let page = store.list_local_intents(&fixture.page(25)).unwrap();
    assert_eq!(page.intents, vec![summary.clone()]);
    assert!(!page.has_more);
    assert!(page.next_cursor.is_none());
    let explanation = store.explain_local_intent(&fixture.selection()).unwrap();
    assert_eq!(explanation.intent, summary);
    assert_eq!(
        explanation.diagnosis,
        if terminal {
            LocalIntentDiagnosis::Terminal
        } else {
            LocalIntentDiagnosis::RecoveryRequired
        }
    );
    assert!(explanation.journal_inspected);
    assert_eq!(store.inspect_run(run_id).unwrap(), before);
    assert_read_connection_unchanged(fixture, &store);
}

fn assert_read_connection_unchanged(fixture: &Fixture, store: &SqliteHubStore) {
    let mut connection = store.connect().unwrap();
    let query_only: bool = connection
        .pragma_query_value(None, "query_only", |row| row.get(0))
        .unwrap();
    assert!(query_only);
    let changes = connection.total_changes();
    let selection = select(&fixture.request);
    super::super::super::observe(&mut connection, &selection).unwrap();
    super::super::super::page(&mut connection, &fixture.page(25)).unwrap();
    explain_with_hook(&mut connection, &selection, || Ok(())).unwrap();
    assert_eq!(connection.total_changes(), changes);
    assert!(connection.is_autocommit());
}

pub(super) fn ordered_requests(fixture: &Fixture, names: &[&str]) -> Vec<PrepareIntentRun> {
    let mut requests = vec![fixture.request.clone()];
    requests.extend(
        names
            .iter()
            .map(|name| fixture.add(name, &fixture.request.owner, &fixture.request.project_id)),
    );
    let at = rows::now_ms().unwrap();
    for request in &requests {
        fixture.set_submitted_at(request, at);
    }
    requests.sort_by(|left, right| right.intent_id.cmp(&left.intent_id));
    requests
}
