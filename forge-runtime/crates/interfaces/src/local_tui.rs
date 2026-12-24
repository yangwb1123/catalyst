//! Local interactive frontend. Sessions and journals use the same Hub queries
//! as the CLI. Provider calls and patch decisions run through existing CLI
//! commands, never through the remote TUI or an embedded shell.
mod board;
mod commands;
mod diff;
mod editor;
mod follow;
mod history;
mod job;
mod keys;
mod log;
mod screen;
mod tasks;
mod terminal;
mod text;

use crate::{
    args::{Args, TuiOptions},
    runtime_domain::Cancellation,
};
use editor::{Compose, Editor};
use forge_runtime_infrastructure::CapStdAgentWorkspace;
use history::{History, Journal, Result};
use log::field;
use serde_json::Value;
use std::{
    io,
    process::ExitCode,
    time::{Duration, Instant},
};
use tasks::Active;
use terminal::Terminal;

#[derive(Clone, Copy, Eq, PartialEq)]
enum Page {
    Sessions,
    Runs,
    Reviews,
    Tasks,
    Approvals,
    Commands,
}

#[derive(Clone, Copy, Eq, PartialEq)]
enum Action {
    Apply,
    Undo,
    Discard,
    Request,
    Approve,
    Reject,
    ApproveCommand,
    RejectCommand,
    Resume,
    CancelTask,
}

impl Action {
    fn verb(self) -> &'static str {
        match self {
            Self::Apply => "apply",
            Self::Undo => "undo",
            Self::Discard => "discard",
            Self::Request => "request",
            Self::Approve | Self::ApproveCommand => "approve",
            Self::Reject | Self::RejectCommand => "reject",
            Self::Resume => "resume",
            Self::CancelTask => "cancel",
        }
    }
    fn title(self) -> &'static str {
        match self {
            Self::Apply => "Apply patch?",
            Self::Undo => "Undo patch?",
            Self::Discard => "Discard proposal?",
            Self::Request => "Request approval?",
            Self::Approve => "Approve and apply?",
            Self::Reject => "Reject patch?",
            Self::ApproveCommand => "Approve command?",
            Self::RejectCommand => "Reject command?",
            Self::Resume => "Resume run?",
            Self::CancelTask => "Cancel task?",
        }
    }

    fn is_approval(self) -> bool {
        matches!(self, Self::Request | Self::Approve | Self::Reject)
    }
}

#[derive(Default)]
struct Reviews {
    entries: Vec<Value>,
    index: usize,
    loaded: bool,
    truncated: bool,
    showing_run: bool,
    patch: Option<Patch>,
}

struct Patch {
    data: Value,
    width: usize,
    lines: Vec<String>,
    partial: bool,
}

impl Reviews {
    fn selected(&self) -> Option<&Value> {
        self.entries.get(self.index)
    }
    fn id(&self) -> Option<&str> {
        self.selected()?.get("checkpoint_id")?.as_str()
    }
}

struct App<'a> {
    args: &'a Args,
    options: &'a TuiOptions,
    project: CapStdAgentWorkspace,
    page: Page,
    history: History,
    board: board::Board,
    journal: Journal,
    reviews: Reviews,
    commands: commands::Inbox,
    editor: Option<Editor>,
    confirm: Option<Action>,
    active: Option<Active>,
    following: Option<follow::Follow>,
    status: String,
    scroll: usize,
    scroll_max: usize,
    help: bool,
}

impl<'a> App<'a> {
    fn open(
        args: &'a Args,
        options: &'a TuiOptions,
        project: CapStdAgentWorkspace,
    ) -> Result<Self> {
        let mut history = History::default();
        history.refresh(args, None)?;
        let journal = history.journal(args, true)?;
        Ok(Self {
            args,
            options,
            project,
            page: Page::Sessions,
            history,
            board: board::Board::default(),
            journal,
            reviews: Reviews::default(),
            commands: commands::Inbox::default(),
            editor: None,
            confirm: None,
            active: None,
            following: None,
            status: "Ready · ? for keyboard shortcuts".into(),
            scroll: usize::MAX,
            scroll_max: 0,
            help: false,
        })
    }

    fn verify_project(&self) -> Result<()> {
        const CHANGED: &str = "Project changed or unavailable · reopen tui";
        let root = self.project.canonical_path();
        let current = CapStdAgentWorkspace::open_selected(root).map_err(|_| CHANGED)?;
        if current.canonical_path() != root
            || current.workspace_identity() != self.project.workspace_identity()
        {
            return Err(CHANGED);
        }
        Ok(())
    }
    fn load(&mut self) -> Result<()> {
        self.journal = Journal::default();
        self.journal = self
            .history
            .journal(self.args, self.page == Page::Sessions)?;
        self.scroll = usize::MAX;
        Ok(())
    }
    fn message(&mut self, error: &str) {
        self.status = format!("! {}", text::safe(error));
    }
    fn scroll_by(&mut self, amount: isize) {
        self.scroll = self
            .scroll
            .min(self.scroll_max)
            .saturating_add_signed(amount);
    }
}

pub(super) fn run(args: &Args, options: &TuiOptions) -> ExitCode {
    match enter(args, options) {
        Ok(()) => ExitCode::SUCCESS,
        Err(error) => {
            eprintln!("Local TUI: {}", text::safe(&error.to_string()));
            ExitCode::FAILURE
        }
    }
}

fn enter(args: &Args, options: &TuiOptions) -> io::Result<()> {
    let shutdown = Cancellation::default();
    let listener = crate::run_command::cancellation_listener(shutdown.clone());
    let mut terminal = Terminal::open()?;
    // Resolve a caller's alias once. Keep the original directory open and
    // use its canonical name in the header, Hub queries and child processes.
    let selected = args
        .project
        .as_deref()
        .ok_or_else(|| io::Error::other("No project"))?;
    let project = CapStdAgentWorkspace::open_selected(selected)
        .map_err(|_| io::Error::other("Cannot open selected project"))?;
    let context = Args {
        state_dir: args.state_dir.clone(),
        project: Some(project.canonical_path().to_owned()),
        command: crate::args::Command::Tui(TuiOptions {
            model: options.model.clone(),
            dev: options.dev,
            accept: options.accept,
        }),
        group: None,
        idempotency_key: None,
        json: false,
    };
    let mut app = App::open(&context, options, project).map_err(io::Error::other)?;
    let result = event_loop(&mut terminal, &mut app, &shutdown);
    listener.abort();
    result
}

fn event_loop(
    terminal: &mut Terminal,
    app: &mut App<'_>,
    shutdown: &Cancellation,
) -> io::Result<()> {
    let mut last_size = (0, 0);
    let mut dirty = true;
    let mut tick = Instant::now();
    let mut stopping = false;
    loop {
        let size = terminal.size();
        let small = size.0 < 64 || size.1 < 16;
        dirty |= app.poll();
        dirty |= app.poll_follow();
        if shutdown.is_cancelled() {
            if app.active.is_none() {
                return Ok(());
            }
            if !stopping {
                app.stop();
                stopping = true;
            }
        }
        if small {
            app.confirm = None;
        }
        if dirty
            || size != last_size
            || (app.active.is_some() && tick.elapsed() >= Duration::from_millis(500))
        {
            let frame = app.frame(size, small);
            terminal.draw(&frame)?;
            dirty = false;
            tick = Instant::now();
            last_size = size;
        }
        if let Some(key) = terminal.poll(if app.active.is_some() { 20 } else { 100 })? {
            if stopping {
                continue;
            }
            match app.key(key, small) {
                Ok(true) => return Ok(()),
                Ok(false) => {}
                Err(error) => app.message(error),
            }
            dirty = true;
        }
    }
}
