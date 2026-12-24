//! Review a single invocation in a second terminal. Only the waiting agent
//! can execute the command. The TUI sends the ID and digest back to the CLI.
mod preview;
#[cfg(test)]
mod tests;

use super::{Action, App, Page, Result, field, tasks::Task, terminal::Key, text::wrap};
use crate::changes::quote_command_text as quote;
use preview::{Meta, Preview};
use serde::Deserialize;
use serde_json::Value;

const CHANGED: &str = "Command changed or expired · g Refresh";

#[derive(Default)]
pub(super) struct Inbox {
    entries: Vec<Meta>,
    loaded: bool,
    truncated: bool,
    pub(super) index: usize,
    pub(super) preview: Option<Preview>,
}

#[derive(Deserialize)]
struct Listing {
    #[serde(rename = "type")]
    kind: String,
    commands: Vec<Meta>,
    truncated: bool,
}

impl Inbox {
    fn install(&mut self, data: Value) -> Result<()> {
        let list: Listing = serde_json::from_value(data).map_err(|_| "Invalid command list")?;
        if list.kind != "command_list" || !list.commands.iter().all(Meta::valid) {
            return Err("Invalid command list");
        }
        let previous = self.entries.get(self.index).map(|row| &row.command_id);
        self.index = list
            .commands
            .iter()
            .position(|row| Some(&row.command_id) == previous)
            .unwrap_or(0);
        self.entries = list.commands;
        self.truncated = list.truncated;
        self.loaded = true;
        Ok(())
    }

    fn selected(&self) -> Result<&Meta> {
        if !self.loaded {
            return Err("Refresh commands with g");
        }
        let row = self.entries.get(self.index).ok_or("Select a command")?;
        if !row.pending() {
            return Err(CHANGED);
        }
        Ok(row)
    }

    pub(super) fn len(&self) -> usize {
        if self.loaded { self.entries.len() } else { 0 }
    }

    pub(super) fn label(&self, index: usize) -> Option<String> {
        if !self.loaded {
            return None;
        }
        let row = self.entries.get(index)?;
        Some(format!("{:02} · {}", index + 1, row.command_id.get(..12)?))
    }

    pub(super) fn details(&self, w: usize) -> (String, Vec<String>) {
        if !self.loaded {
            return ("Refresh commands".into(), vec!["g  Load inbox".into()]);
        }
        let title = if self.truncated {
            "Command inbox · partial list"
        } else {
            "Command inbox"
        };
        let Some(row) = self.entries.get(self.index) else {
            let empty = if self.truncated {
                "No pending command in scanned entries"
            } else {
                "No commands waiting"
            };
            let mut lines = vec![empty.into(), String::new()];
            lines.extend(wrap(
                "In another terminal, start agent --dev --approve-commands for this project.",
                w,
            ));
            return (title.into(), lines);
        };
        let mut lines = vec![row.command_id.clone()];
        if row.pending() {
            let expiry = row.expires_at_ms / 1000;
            lines.push(format!(
                "Pending · expires {:02}:{:02}:{:02} UTC",
                expiry / 3600 % 24,
                expiry / 60 % 60,
                expiry % 60,
            ));
            lines.push("Enter  Review command and arguments".into());
        } else {
            lines.push("Expired · g Refresh".into());
        }
        lines.extend(wrap(&format!("Run  {}", quote(&row.run_id)), w));
        lines.extend(wrap(
            &format!("Tool event  {}", row.tool_started_sequence),
            w,
        ));
        lines.push("Command SHA-256".into());
        lines.extend(wrap(&row.command_sha256, w));
        (title.into(), lines)
    }

    pub(super) fn hints(&self, dev: bool) -> &'static str {
        if self.preview.is_none() {
            "↑↓ Select   Enter Inspect   g Refresh   q Quit"
        } else if dev {
            "a Approve   x Reject   ↑↓ Scroll   g Refresh   Esc Back"
        } else {
            "Esc Back    ↑↓ Scroll    View only · use tui --dev to decide"
        }
    }
}

impl App<'_> {
    pub(super) fn list_commands(&mut self, receipt: Option<&'static str>) -> Result<()> {
        self.commands.loaded = false;
        self.commands.preview = None;
        self.scroll = 0;
        self.launch(
            Task::ListCommands(receipt),
            &["approvals", "commands"],
            None,
            None,
        )
    }

    pub(super) fn command_key(&mut self, key: &Key) -> Result<()> {
        match key {
            Key::Char('g') => self.list_commands(None)?,
            Key::Esc => {
                self.commands.preview = None;
                self.scroll = 0;
                self.status = "g Refresh".into();
            }
            Key::Enter if self.commands.preview.is_none() => {
                let id = self.commands.selected()?.command_id.clone();
                self.launch(
                    Task::PreviewCommand,
                    &["approvals", "command", &id],
                    None,
                    None,
                )?;
            }
            Key::Char(key @ ('a' | 'x')) => {
                self.checked_command()?;
                self.confirm = Some(if *key == 'a' {
                    Action::ApproveCommand
                } else {
                    Action::RejectCommand
                });
            }
            _ => {}
        }
        Ok(())
    }

    fn checked_command(&self) -> Result<&Meta> {
        if self.page != Page::Commands || !self.options.dev {
            return Err("Start tui --dev to decide a command");
        }
        let view = self
            .commands
            .preview
            .as_ref()
            .ok_or("Open a command first")?;
        if self.commands.selected()? != &view.meta {
            return Err(CHANGED);
        }
        Ok(&view.meta)
    }

    pub(super) fn decide_command(&mut self, action: Action) -> Result<()> {
        let row = self.checked_command()?;
        let id = row.command_id.clone();
        let sha = row.command_sha256.clone();
        self.launch(
            Task::Decide(action),
            &["approvals", action.verb(), &id, "--confirm", &sha],
            None,
            None,
        )
    }

    pub(super) fn finish_command(
        &mut self,
        task: Task,
        code: Option<i32>,
        error: Option<&str>,
        response: Option<Value>,
    ) -> Result<()> {
        // Invalidate both the selection and the preview on any error.
        let mut inbox = std::mem::take(&mut self.commands);
        if code != Some(0) {
            if let Task::ListCommands(Some(receipt)) = task {
                self.status = format!("{receipt} · Refresh failed · g Retry");
            } else {
                self.message(error.unwrap_or("Command unavailable · g Refresh"));
            }
            return Ok(());
        }
        let data = response.ok_or("Missing command response · g Refresh")?;
        match task {
            Task::ListCommands(receipt) => {
                inbox.install(data)?;
                self.status = receipt
                    .unwrap_or("g Refresh · Enter to inspect a command")
                    .into();
            }
            Task::PreviewCommand => {
                inbox.preview = Some(Preview::new(data, inbox.selected()?)?);
                self.status = "Review all arguments · runs as you · no sandbox".into();
            }
            Task::Decide(action) => {
                let view = inbox.preview.as_ref().ok_or(CHANGED)?;
                let message = view.receipt(action, &data)?;
                return self.list_commands(Some(message));
            }
            _ => return Err("Unexpected command response"),
        }
        self.commands = inbox;
        self.scroll = 0;
        Ok(())
    }
}
