//! A bounded, cross-session view. The same summaries feed the TUI and the
//! JSON Lines service. Status describes durable history, not worker liveness.
#[cfg(unix)]
use super::{Args, Service};
use super::{
    Error, Request, Result, Runtime,
    cursor::Position,
    pages::{MAX_JSON_INTEGER, Page},
    request::valid_id,
};
use crate::runtime_domain::{OwnedRunCursor, OwnedRunSummary};
use serde::Serialize;

#[derive(Clone, Debug, Serialize)]
pub(crate) struct Task {
    pub conversation_id: String,
    pub title: String,
    #[serde(flatten)]
    pub summary: OwnedRunSummary,
    pub control: bool,
}

impl Runtime {
    fn task_rows(
        &self,
        before: Option<&OwnedRunCursor>,
        limit: usize,
    ) -> Result<(Vec<Task>, bool)> {
        let (rows, more) = self.reader.tasks(before, limit)?;
        if rows.len() > limit || (more && rows.is_empty()) {
            return Err(Error::InvalidState);
        }
        let mut tasks = Vec::with_capacity(rows.len());
        for row in rows {
            if !valid_id(&row.conversation_id)
                || !valid_id(&row.summary.run_id)
                || !valid_id(&row.summary.prompt_id)
                || row.summary.latest_sequence > MAX_JSON_INTEGER
                || row.summary.created_at_ms > MAX_JSON_INTEGER
            {
                return Err(Error::InvalidState);
            }
            tasks.push(Task {
                conversation_id: row.conversation_id,
                title: row.title,
                summary: row.summary,
                control: row.control,
            });
        }
        Ok((tasks, more))
    }

    pub(super) fn tasks(&self, req: &Request) -> Result<Page> {
        let before = self
            .scope
            .before(req)?
            .map(|(created_at_ms, run_id)| OwnedRunCursor {
                created_at_ms,
                run_id,
            });
        let (mut tasks, has_more) = self.task_rows(before.as_ref(), req.limit())?;
        // Advance past all examined rows, including a page with zero matches.
        // Never chase an unbounded number of journals to fill a filtered page.
        let scanned = tasks.len();
        let next_cursor = if has_more {
            let row = &tasks.last().ok_or(Error::InvalidState)?.summary;
            Some(
                self.scope
                    .encode(req, &Position::List(row.created_at_ms, row.run_id.clone()))?,
            )
        } else {
            None
        };
        if let Some(status) = req.status()? {
            tasks.retain(|task| task.summary.status == status);
        }
        Ok(Page::Tasks {
            tasks,
            scanned,
            has_more,
            next_cursor,
        })
    }
}

#[cfg(unix)]
pub(crate) fn task_page(
    args: &Args,
    before: Option<&OwnedRunCursor>,
    limit: usize,
) -> std::result::Result<(Vec<Task>, bool), &'static str> {
    // Reopen the current project on every explicit page request. Selection
    // and prior pages confer no authority to obtain an answer or cancel.
    Service::new(args)
        .connect()
        .and_then(|view| view.task_rows(before, limit))
        .map_err(|_| "Cannot read local tasks. Refresh the project and try again.")
}

#[cfg(unix)]
pub(crate) fn cancel_task(
    args: &Args,
    session: &str,
    run: &str,
) -> std::result::Result<(), &'static str> {
    Service::new(args)
        .request_cancel(session, run)
        .map(|_| ())
        .map_err(|_| "Cannot request cancellation. Refresh to check the task.")
}

#[cfg(unix)]
pub(crate) fn task_answer(
    args: &Args,
    session: &str,
    run: &str,
) -> std::result::Result<String, &'static str> {
    let (_, answer) = Service::new(args)
        .connect()
        .and_then(|view| Ok(view.reader.control_result(session, run)?))
        .map_err(|_| "Task unavailable. Refresh to check access.")?;
    answer.ok_or("No completed answer available")
}
