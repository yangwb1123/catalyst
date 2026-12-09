#![cfg(unix)]

#[path = "cli_agent_e2e_support/mod.rs"]
#[allow(dead_code)]
mod e2e_support;
#[path = "cli_agent_lookup_support/mod.rs"]
mod lookup;

use forge_runtime_domain::ConversationScope;
use lookup::{Fixture, assert_completed, assert_rejected};

#[test]
fn completed_replay_ignores_unrelated_corrupt_project_name() {
    let fixture = Fixture::completed();
    fixture.mutate(
        "UPDATE projects SET name = x'80' WHERE id = ?1",
        &fixture.other_project_id,
    );
    assert_exact_replays_are_read_only(fixture);
}

#[test]
fn completed_replay_ignores_unrelated_corrupt_group_name() {
    let fixture = Fixture::completed();
    fixture.mutate(
        "UPDATE groups SET name = x'80' WHERE id = ?1",
        &fixture.group_id,
    );
    assert_exact_replays_are_read_only(fixture);
}

#[test]
fn completed_replay_ignores_corrupt_conversation_in_same_project() {
    let fixture = Fixture::completed();
    corrupt_other_session(
        &fixture,
        &ConversationScope::Project(fixture.project_id.clone()),
    );
    assert_exact_replays_are_read_only(fixture);
}

#[test]
fn completed_replay_ignores_corrupt_conversation_in_other_project() {
    let fixture = Fixture::completed();
    corrupt_other_session(
        &fixture,
        &ConversationScope::Project(fixture.other_project_id.clone()),
    );
    assert_exact_replays_are_read_only(fixture);
}

#[test]
fn completed_replay_ignores_corrupt_global_and_group_conversations() {
    let fixture = Fixture::completed();
    for (scope, key) in [
        (ConversationScope::Global, "global-noise"),
        (
            ConversationScope::Group(fixture.group_id.clone()),
            "group-noise",
        ),
    ] {
        let id = fixture.session(&scope, key);
        fixture.mutate("UPDATE conversations SET title = x'80' WHERE id = ?1", &id);
    }
    assert_exact_replays_are_read_only(fixture);
}

fn assert_exact_replays_are_read_only(fixture: Fixture) {
    let before = fixture.snapshot();
    assert_completed(&fixture.invoke(None));
    assert_eq!(
        fixture.snapshot(),
        before,
        "default completed replay is read-only"
    );
    assert_completed(&fixture.invoke(Some(&fixture.session_id)));
    assert_eq!(
        fixture.snapshot(),
        before,
        "explicit completed replay is read-only"
    );
    fixture.assert_run_counts(1, 2);
    fixture.finish(1);
}

fn corrupt_other_session(fixture: &Fixture, scope: &ConversationScope) {
    let id = fixture.session(scope, "unrelated-session-key");
    fixture.mutate("UPDATE conversations SET title = x'80' WHERE id = ?1", &id);
}

#[test]
fn completed_replay_rejects_corrupt_selected_project_without_mutation() {
    let fixture = Fixture::completed();
    fixture.mutate(
        "UPDATE projects SET name = x'80' WHERE id = ?1",
        &fixture.project_id,
    );
    assert_replay_rejected_read_only(fixture, "store data is corrupt");
}

#[test]
fn completed_replay_rejects_corrupt_selected_session_without_mutation() {
    let fixture = Fixture::completed();
    fixture.mutate(
        "UPDATE conversations SET title = x'80' WHERE id = ?1",
        &fixture.session_id,
    );
    assert_replay_rejected_read_only(fixture, "store data is corrupt");
}

#[test]
fn completed_replay_rejects_missing_original_session_without_mutation() {
    let fixture = Fixture::completed();
    fixture.remove_original_session();
    assert_replay_rejected_read_only(fixture, "idempotency conflict: session");
}

#[test]
fn completed_replay_rejects_original_session_with_wrong_scope_without_mutation() {
    let fixture = Fixture::completed();
    fixture.mutate(
        "UPDATE conversations SET scope_kind = 'global', scope_id = NULL WHERE id = ?1",
        &fixture.session_id,
    );
    assert_replay_rejected_read_only(fixture, "idempotency conflict: session");
}

#[test]
fn completed_replay_rejects_original_session_moved_to_another_project() {
    let fixture = Fixture::completed();
    fixture.mutate(
        "UPDATE conversations SET scope_id = (
            SELECT id FROM projects WHERE id != (SELECT project_id FROM runs)
         ) WHERE id = ?1",
        &fixture.session_id,
    );
    assert_replay_rejected_read_only(fixture, "idempotency conflict: session");
}

fn assert_replay_rejected_read_only(fixture: Fixture, message: &str) {
    let before = fixture.snapshot();
    for selected in [None, Some(fixture.session_id.as_str())] {
        assert_rejected(&fixture.invoke(selected), message);
        assert_eq!(fixture.snapshot(), before);
    }
    fixture.finish(1);
}

#[test]
fn completed_replay_rejects_project_and_session_selection_drift_without_mutation() {
    let fixture = Fixture::completed();
    let other = fixture.session(
        &ConversationScope::Project(fixture.project_id.clone()),
        "alternate-session",
    );
    let foreign = fixture.session(
        &ConversationScope::Project(fixture.other_project_id.clone()),
        "foreign-session",
    );
    let before = fixture.snapshot();
    assert_rejected(
        &fixture.invoke_at(&fixture.other_project, None),
        "idempotency conflict: project",
    );
    assert_eq!(fixture.snapshot(), before);
    for selected in [&other, &foreign, "missing-session"] {
        assert_rejected(
            &fixture.invoke(Some(selected)),
            "idempotency conflict: session",
        );
        assert_eq!(fixture.snapshot(), before);
    }
    fixture.finish(1);
}

#[test]
fn completed_replay_requires_default_title_unless_original_session_is_explicit() {
    let fixture = Fixture::completed();
    fixture.mutate(
        "UPDATE conversations SET title = 'My custom Agent session' WHERE id = ?1",
        &fixture.session_id,
    );
    let before = fixture.snapshot();
    assert_rejected(&fixture.invoke(None), "idempotency conflict: session");
    assert_eq!(fixture.snapshot(), before);
    assert_completed(&fixture.invoke(Some(&fixture.session_id)));
    assert_eq!(fixture.snapshot(), before);
    fixture.finish(1);
}

#[test]
fn explicit_new_agent_ignores_corrupt_unrelated_rows_and_sends_once() {
    let fixture = Fixture::new();
    corrupt_other_session(
        &fixture,
        &ConversationScope::Project(fixture.project_id.clone()),
    );
    fixture.mutate(
        "UPDATE projects SET name = x'80' WHERE id = ?1",
        &fixture.other_project_id,
    );
    fixture.mutate(
        "UPDATE groups SET name = x'80' WHERE id = ?1",
        &fixture.group_id,
    );

    assert_completed(&fixture.invoke(Some(&fixture.session_id)));
    fixture.assert_run_counts(1, 2);
    fixture.assert_run_session(&fixture.session_id);
    let completed = fixture.snapshot();
    assert_completed(&fixture.invoke(Some(&fixture.session_id)));
    assert_eq!(fixture.snapshot(), completed);
    fixture.finish(1);
}

#[test]
fn explicit_new_agent_rejects_missing_or_wrong_scope_without_mutation_or_requests() {
    let fixture = Fixture::new();
    let foreign = fixture.session(
        &ConversationScope::Project(fixture.other_project_id.clone()),
        "foreign-session",
    );
    let global = fixture.session(&ConversationScope::Global, "global-session");
    let grouped = fixture.session(
        &ConversationScope::Group(fixture.group_id.clone()),
        "group-session",
    );
    let before = fixture.snapshot();
    for selected in [&foreign, &global, &grouped, "missing-session"] {
        assert_rejected(
            &fixture.invoke(Some(selected)),
            "does not belong to the selected Project",
        );
        assert_eq!(fixture.snapshot(), before);
    }
    fixture.assert_run_counts(0, 0);
    fixture.finish(0);
}

#[test]
fn explicit_new_agent_rejects_corrupt_selected_session_without_mutation_or_requests() {
    let fixture = Fixture::new();
    fixture.mutate(
        "UPDATE conversations SET title = x'80' WHERE id = ?1",
        &fixture.session_id,
    );
    let before = fixture.snapshot();
    assert_rejected(
        &fixture.invoke(Some(&fixture.session_id)),
        "store data is corrupt",
    );
    assert_eq!(fixture.snapshot(), before);
    fixture.assert_run_counts(0, 0);
    fixture.finish(0);
}

#[test]
fn local_same_user_agent_can_select_owned_session_with_custom_title() {
    let fixture = Fixture::new();
    let owned = fixture.owned_session();
    assert_completed(&fixture.invoke(Some(&owned)));
    fixture.assert_run_counts(1, 2);
    fixture.assert_run_session(&owned);
    let completed = fixture.snapshot();
    assert_completed(&fixture.invoke(Some(&owned)));
    assert_eq!(fixture.snapshot(), completed);
    assert_rejected(&fixture.invoke(None), "idempotency conflict: session");
    assert_eq!(fixture.snapshot(), completed);
    fixture.finish(1);
}
