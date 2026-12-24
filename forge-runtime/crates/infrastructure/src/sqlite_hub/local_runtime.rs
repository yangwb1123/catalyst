//! Local history is limited to ownerless Project Conversations. Each page
//! authorizes its entire scope and reads its data in one fresh WAL snapshot.
use std::{
    path::{Component, Path, PathBuf},
    sync::Mutex,
};

use rusqlite::{OptionalExtension, Transaction, params};

use super::{
    Conversation, HubEntity, HubStoreError, MAX_HUB_ENTITY_ID_BYTES, OwnedRunCursor, OwnedRunPage,
    OwnedRunSummary, OwnedRunTimelinePage,
    owned_run_read::{
        corrupt, invalid_page, local_run_summary, not_found_conversation, scoped_timeline,
        validate_identifier,
    },
    read, read_error, rows, schema, unavailable,
};

mod control;
mod pages;
mod tasks;

const MAX_PAGE: usize = 32;

/// Project-scoped Run metadata and its session. The control marker describes
/// the stored key bindings only. Every control request rechecks authorization.
#[derive(Clone, Debug, Eq, PartialEq)]
pub struct LocalTask {
    pub conversation_id: String,
    pub title: String,
    pub summary: OwnedRunSummary,
    pub control: bool,
}

/// A live, read-only view of one registered Project's local history.
/// No transaction or WAL snapshot is retained between calls.
pub struct LocalRuntimeReader {
    connection: Mutex<schema::RuntimeConnection>,
    project_path: String,
    project_id: String,
}

impl LocalRuntimeReader {
    /// Bind an existing, current-schema Hub to an exact canonical Project path.
    /// The caller supplies the normalized path. No workspace is opened.
    ///
    /// # Errors
    /// Rejects missing, unsafe or incompatible state and unknown Projects.
    pub fn open(database: &Path, project: &Path) -> Result<Self, HubStoreError> {
        let path = project_path(project)?;
        let mut connection = schema::RuntimeConnection::new(database);
        let project_id = connection.snapshot(|tx| {
            tx.query_row(
                "SELECT id FROM projects WHERE canonical_path = ?1",
                [path],
                |row| Ok(pages::checked_id(row).map(str::to_owned)),
            )
            .optional()
            .map_err(read_error)?
            .ok_or_else(|| read::not_found(HubEntity::Project, path))?
        })?;
        Ok(Self {
            connection: Mutex::new(connection),
            project_path: path.to_owned(),
            project_id,
        })
    }

    /// The registered Project bound at open.
    #[must_use]
    pub fn project_id(&self) -> &str {
        &self.project_id
    }

    /// List ownerless sessions newest first, before an exclusive creation key.
    ///
    /// # Errors
    /// Rejects invalid keys, page limits outside 1..=32 and inaccessible state.
    pub fn sessions(
        &self,
        before: Option<(u64, &str)>,
        limit: usize,
    ) -> Result<(Vec<Conversation>, bool), HubStoreError> {
        let size = page_limit(limit)?;
        self.snapshot(|tx| {
            let key = before
                .map(|(time, id)| {
                    check_session(tx, self.project_id(), id, Some(time)).map(|t| (t, id))
                })
                .transpose()?;
            pages::sessions(tx, self.project_id(), key, size)
        })
    }

    /// List scalar Run summaries for one local session in descending creation order.
    ///
    /// # Errors
    /// Rejects hidden sessions, invalid keys or limits, and unreadable summaries.
    pub fn runs(
        &self,
        conversation_id: &str,
        before: Option<&OwnedRunCursor>,
        limit: usize,
    ) -> Result<OwnedRunPage, HubStoreError> {
        let size = page_limit(limit)?;
        self.snapshot(|tx| {
            check_session(tx, self.project_id(), conversation_id, None)?;
            let key = before
                .map(|cursor| {
                    self.check_run(
                        tx,
                        conversation_id,
                        &cursor.run_id,
                        Some(cursor.created_at_ms),
                    )
                    .map(|t| (t, cursor.run_id.as_str()))
                })
                .transpose()?;
            pages::runs(tx, self.project_id(), conversation_id, key, size)
        })
    }

    /// Read payload-free markers and the latest Run summary in the same snapshot.
    /// A page can end before the current head, including a terminal head.
    ///
    /// # Errors
    /// Rejects hidden Runs, invalid limits, future sequences, and corrupt events.
    pub fn events(
        &self,
        conversation_id: &str,
        run_id: &str,
        after_sequence: u64,
        limit: usize,
    ) -> Result<(OwnedRunTimelinePage, OwnedRunSummary), HubStoreError> {
        let size = page_limit(limit)?;
        let after =
            i64::try_from(after_sequence).map_err(|_| invalid_page("invalid Run sequence"))?;
        self.snapshot(|tx| {
            check_session(tx, self.project_id(), conversation_id, None)?;
            self.check_run(tx, conversation_id, run_id, None)?;
            let summary = local_run_summary(tx, conversation_id, run_id, &mut 0)?
                .ok_or_else(|| corrupt("latest Run event exceeds its byte limit"))?;
            if after_sequence > summary.latest_sequence {
                return Err(invalid_page("Run sequence exceeds the journal head"));
            }
            let page = scoped_timeline(
                tx,
                conversation_id,
                run_id,
                after,
                limit,
                i64::from(size + 1),
            )?;
            Ok((page, summary))
        })
    }

    fn snapshot<T>(
        &self,
        read_page: impl Fn(&Transaction<'_>) -> Result<T, HubStoreError>,
    ) -> Result<T, HubStoreError> {
        let mut connection = self
            .connection
            .lock()
            .map_err(|_| unavailable("local reader lock failed"))?;
        connection.snapshot(|tx| {
            check_project(tx, self.project_id(), &self.project_path)?;
            read_page(tx)
        })
    }

    fn check_run(
        &self,
        tx: &Transaction<'_>,
        conversation_id: &str,
        id: &str,
        cursor: Option<u64>,
    ) -> Result<i64, HubStoreError> {
        validate_identifier(id, "Run")?;
        let created = tx
            .query_row(
                "SELECT created_at_ms FROM runs
             WHERE id = ?1 AND conversation_id = ?2 AND project_id = ?3",
                params![id, conversation_id, self.project_id],
                |row| row.get(0),
            )
            .optional()
            .map_err(read_error)?;
        check_key(conversation_id, created, cursor)
    }
}

fn project_path(project: &Path) -> Result<&str, HubStoreError> {
    if !project.is_absolute()
        || project
            .components()
            .any(|c| matches!(c, Component::ParentDir))
        || project.components().collect::<PathBuf>().as_os_str() != project.as_os_str()
    {
        return Err(HubStoreError::Conflict {
            entity: HubEntity::Project,
            message: "expected a normalized absolute Project path".into(),
        });
    }
    rows::path_text(project)
}

fn check_project(tx: &Transaction<'_>, id: &str, path: &str) -> Result<(), HubStoreError> {
    tx.query_row(
        "SELECT 1 FROM projects WHERE id = ?1 AND canonical_path = ?2",
        params![id, path],
        |_| Ok(()),
    )
    .optional()
    .map_err(read_error)?
    .ok_or_else(|| read::not_found(HubEntity::Project, id))
}

fn check_session(
    tx: &Transaction<'_>,
    project_id: &str,
    id: &str,
    cursor: Option<u64>,
) -> Result<i64, HubStoreError> {
    validate_identifier(id, "Conversation")?;
    let created = tx
        .query_row(
            "SELECT created_at_ms FROM conversations AS c
             WHERE c.id = ?1 AND c.scope_kind = 'project' AND c.scope_id = ?2
               AND NOT EXISTS (SELECT 1 FROM conversation_owners WHERE conversation_id = c.id)",
            params![id, project_id],
            |row| row.get(0),
        )
        .optional()
        .map_err(read_error)?;
    check_key(id, created, cursor)
}

fn check_key(
    conversation_id: &str,
    created: Option<i64>,
    cursor: Option<u64>,
) -> Result<i64, HubStoreError> {
    if let Some(time) = cursor {
        let time = i64::try_from(time)
            .map_err(|_| invalid_page("local history timestamp out of range"))?;
        if created != Some(time) {
            return Err(invalid_page("invalid local history cursor"));
        }
    }
    created.ok_or_else(|| not_found_conversation(conversation_id))
}

fn page_limit(limit: usize) -> Result<u16, HubStoreError> {
    if !(1..=MAX_PAGE).contains(&limit) {
        return Err(invalid_page("invalid local history limit"));
    }
    u16::try_from(limit).map_err(|_| invalid_page("local history limit out of range"))
}
