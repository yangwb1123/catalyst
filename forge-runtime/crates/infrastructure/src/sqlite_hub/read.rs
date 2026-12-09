use std::path::Path;

use rusqlite::{Connection, OptionalExtension, TransactionBehavior, params};

use super::{
    Conversation, ConversationScope, GroupProjectMember, HubEntity, HubSnapshot, HubStoreError,
    Project, SessionGroup, read_error, rows,
};

const PROJECT_COLUMNS: &str = "id, name, canonical_path, created_at_ms";
const CONVERSATION_COLUMNS: &str = "id, scope_kind, scope_id, title, created_at_ms, updated_at_ms";
const GROUP_COLUMNS: &str = "id, name, created_at_ms";
const MEMBER_COLUMNS: &str = "group_id, project_id, role, added_at_ms";

type SnapshotParts = (Vec<Project>, Vec<SessionGroup>, Vec<GroupProjectMember>);

pub(super) fn project_by_path(
    connection: &Connection,
    absolute_path: &Path,
) -> Result<Option<Project>, HubStoreError> {
    project_by_path_with_observer(connection, absolute_path, |_| {})
}

fn project_by_path_with_observer(
    connection: &Connection,
    absolute_path: &Path,
    after_query: impl FnOnce(&rusqlite::Statement<'_>),
) -> Result<Option<Project>, HubStoreError> {
    let path = rows::path_text(absolute_path)?;
    // The existing BINARY UNIQUE canonical_path index makes this an exact
    // single-row lookup, independent of other Projects and Hub entities.
    let mut statement = connection
        .prepare(&format!(
            "SELECT {PROJECT_COLUMNS} FROM projects WHERE canonical_path = ?1"
        ))
        .map_err(read_error)?;
    let project = statement
        .query_row([path], rows::project)
        .optional()
        .map_err(read_error)?;
    after_query(&statement);
    Ok(project)
}

#[cfg(test)]
#[path = "tests/project_path_read.rs"]
mod project_path_tests;

pub(super) fn conversation_by_id(
    connection: &Connection,
    conversation_id: &str,
) -> Result<Option<Conversation>, HubStoreError> {
    conversation_by_id_with_observer(connection, conversation_id, |_| {})
}

fn conversation_by_id_with_observer(
    connection: &Connection,
    conversation_id: &str,
    after_query: impl FnOnce(&rusqlite::Statement<'_>),
) -> Result<Option<Conversation>, HubStoreError> {
    // The existing BINARY primary-key index selects only this Conversation's
    // metadata, without reading Prompt history, owners, or other Hub entities.
    let mut statement = connection
        .prepare(&format!(
            "SELECT {CONVERSATION_COLUMNS} FROM conversations WHERE id = ?1"
        ))
        .map_err(read_error)?;
    let conversation = statement
        .query_row([conversation_id], rows::conversation)
        .optional()
        .map_err(read_error)?;
    after_query(&statement);
    Ok(conversation)
}

#[cfg(test)]
#[path = "tests/conversation_id_read.rs"]
mod conversation_id_tests;

pub(super) fn snapshot(
    connection: &mut Connection,
    scope: &ConversationScope,
) -> Result<HubSnapshot, HubStoreError> {
    let transaction = connection
        .transaction_with_behavior(TransactionBehavior::Deferred)
        .map_err(read_error)?;
    let snapshot = snapshot_locked(&transaction, scope)?;
    transaction.commit().map_err(read_error)?;
    Ok(snapshot)
}

pub(super) fn snapshot_locked(
    connection: &Connection,
    scope: &ConversationScope,
) -> Result<HubSnapshot, HubStoreError> {
    let (projects, groups, members) = match scope {
        ConversationScope::Global => (
            list_projects(connection)?,
            list_groups(connection)?,
            list_group_members(connection)?,
        ),
        ConversationScope::Project(id) => project_snapshot_parts(connection, id)?,
        ConversationScope::Group(id) => group_snapshot_parts(connection, id)?,
    };
    Ok(HubSnapshot {
        scope: scope.clone(),
        projects,
        conversations: list_conversations(connection, scope)?,
        groups,
        group_project_members: members,
    })
}

pub(super) fn list_conversations(
    connection: &Connection,
    scope: &ConversationScope,
) -> Result<Vec<Conversation>, HubStoreError> {
    if matches!(scope, ConversationScope::Global) {
        return query_conversations(
            connection,
            &format!(
                "SELECT {CONVERSATION_COLUMNS} FROM conversations
                 ORDER BY updated_at_ms DESC, id DESC"
            ),
            [],
        );
    }
    ensure_scope_exists(connection, scope)?;
    let (kind, id) = rows::scope_parts(scope);
    query_conversations(
        connection,
        &format!(
            "SELECT {CONVERSATION_COLUMNS} FROM conversations
             WHERE scope_kind = ?1 AND scope_id = ?2
             ORDER BY updated_at_ms DESC, id DESC"
        ),
        params![kind, id],
    )
}

pub(super) fn list_groups(connection: &Connection) -> Result<Vec<SessionGroup>, HubStoreError> {
    let mut statement = connection
        .prepare(&format!(
            "SELECT {GROUP_COLUMNS} FROM groups ORDER BY name COLLATE NOCASE, id"
        ))
        .map_err(read_error)?;
    statement
        .query_map([], rows::group)
        .map_err(read_error)?
        .collect::<Result<Vec<_>, _>>()
        .map_err(read_error)
}

fn list_projects(connection: &Connection) -> Result<Vec<Project>, HubStoreError> {
    let mut statement = connection
        .prepare(&format!(
            "SELECT {PROJECT_COLUMNS} FROM projects
             ORDER BY name COLLATE NOCASE, id"
        ))
        .map_err(read_error)?;
    statement
        .query_map([], rows::project)
        .map_err(read_error)?
        .collect::<Result<Vec<_>, _>>()
        .map_err(read_error)
}

fn project_snapshot_parts(
    connection: &Connection,
    project_id: &str,
) -> Result<SnapshotParts, HubStoreError> {
    let project = find_project(connection, project_id)?
        .ok_or_else(|| not_found(HubEntity::Project, project_id))?;
    let groups = project_groups(connection, project_id)?;
    let members = members_for_groups(connection, &groups)?;
    Ok((vec![project], groups, members))
}

fn group_snapshot_parts(
    connection: &Connection,
    group_id: &str,
) -> Result<SnapshotParts, HubStoreError> {
    let group =
        find_group(connection, group_id)?.ok_or_else(|| not_found(HubEntity::Group, group_id))?;
    let members = members_for_group(connection, group_id)?;
    let projects = projects_for_members(connection, &members)?;
    Ok((projects, vec![group], members))
}

fn find_project(
    connection: &Connection,
    project_id: &str,
) -> Result<Option<Project>, HubStoreError> {
    connection
        .query_row(
            &format!("SELECT {PROJECT_COLUMNS} FROM projects WHERE id = ?1"),
            [project_id],
            rows::project,
        )
        .optional()
        .map_err(read_error)
}

fn find_group(
    connection: &Connection,
    group_id: &str,
) -> Result<Option<SessionGroup>, HubStoreError> {
    connection
        .query_row(
            &format!("SELECT {GROUP_COLUMNS} FROM groups WHERE id = ?1"),
            [group_id],
            rows::group,
        )
        .optional()
        .map_err(read_error)
}

fn ensure_scope_exists(
    connection: &Connection,
    scope: &ConversationScope,
) -> Result<(), HubStoreError> {
    let found = match scope {
        ConversationScope::Global => return Ok(()),
        ConversationScope::Project(id) => find_project(connection, id)?.is_some(),
        ConversationScope::Group(id) => find_group(connection, id)?.is_some(),
    };
    if found {
        return Ok(());
    }
    let (entity, id) = match scope {
        ConversationScope::Project(id) => (HubEntity::Project, id.as_str()),
        ConversationScope::Group(id) => (HubEntity::Group, id.as_str()),
        ConversationScope::Global => unreachable!("global scope returned above"),
    };
    Err(not_found(entity, id))
}

pub(super) fn ensure_conversation_exists(
    connection: &Connection,
    conversation_id: &str,
) -> Result<(), HubStoreError> {
    let found = connection
        .query_row(
            "SELECT 1 FROM conversations WHERE id = ?1",
            [conversation_id],
            |_| Ok(()),
        )
        .optional()
        .map_err(read_error)?
        .is_some();
    if found {
        Ok(())
    } else {
        Err(not_found(HubEntity::Conversation, conversation_id))
    }
}

fn project_groups(
    connection: &Connection,
    project_id: &str,
) -> Result<Vec<SessionGroup>, HubStoreError> {
    let sql = format!(
        "SELECT g.{GROUP_COLUMNS} FROM groups g
         JOIN group_projects gp ON gp.group_id = g.id
         WHERE gp.project_id = ?1 ORDER BY g.name COLLATE NOCASE, g.id"
    );
    let mut statement = connection.prepare(&sql).map_err(read_error)?;
    statement
        .query_map([project_id], rows::group)
        .map_err(read_error)?
        .collect::<Result<Vec<_>, _>>()
        .map_err(read_error)
}

fn list_group_members(connection: &Connection) -> Result<Vec<GroupProjectMember>, HubStoreError> {
    query_members(
        connection,
        &format!(
            "SELECT {MEMBER_COLUMNS} FROM group_projects
             ORDER BY group_id, role, project_id"
        ),
        [],
    )
}

fn members_for_group(
    connection: &Connection,
    group_id: &str,
) -> Result<Vec<GroupProjectMember>, HubStoreError> {
    query_members(
        connection,
        &format!(
            "SELECT {MEMBER_COLUMNS} FROM group_projects
             WHERE group_id = ?1 ORDER BY role, project_id"
        ),
        [group_id],
    )
}

fn members_for_groups(
    connection: &Connection,
    groups: &[SessionGroup],
) -> Result<Vec<GroupProjectMember>, HubStoreError> {
    let mut members = Vec::new();
    for group in groups {
        members.extend(members_for_group(connection, &group.id)?);
    }
    Ok(members)
}

fn projects_for_members(
    connection: &Connection,
    members: &[GroupProjectMember],
) -> Result<Vec<Project>, HubStoreError> {
    let mut projects = Vec::with_capacity(members.len());
    for member in members {
        let project = find_project(connection, &member.project_id)?
            .ok_or_else(|| not_found(HubEntity::Project, &member.project_id))?;
        projects.push(project);
    }
    Ok(projects)
}

fn query_conversations<P>(
    connection: &Connection,
    sql: &str,
    parameters: P,
) -> Result<Vec<Conversation>, HubStoreError>
where
    P: rusqlite::Params,
{
    let mut statement = connection.prepare(sql).map_err(read_error)?;
    statement
        .query_map(parameters, rows::conversation)
        .map_err(read_error)?
        .collect::<Result<Vec<_>, _>>()
        .map_err(read_error)
}

fn query_members<P>(
    connection: &Connection,
    sql: &str,
    parameters: P,
) -> Result<Vec<GroupProjectMember>, HubStoreError>
where
    P: rusqlite::Params,
{
    let mut statement = connection.prepare(sql).map_err(read_error)?;
    statement
        .query_map(parameters, rows::group_member)
        .map_err(read_error)?
        .collect::<Result<Vec<_>, _>>()
        .map_err(read_error)
}

pub(super) fn not_found(entity: HubEntity, id: &str) -> HubStoreError {
    HubStoreError::NotFound {
        entity,
        id: id.into(),
    }
}
