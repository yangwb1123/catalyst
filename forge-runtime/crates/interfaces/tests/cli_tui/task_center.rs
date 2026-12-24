//! Drive the same cross-process task list through the actual Unix terminal.
#[allow(dead_code)]
#[path = "../cli_runtime_control/client.rs"]
mod client;
#[path = "../cli_runtime_tasks/seed.rs"]
mod seed;

use super::{LocalResponses, Screen, final_stream, incomplete_read};
use client::{Fixture, scoped, submit};
use seed::observed;

fn open(f: &Fixture) -> Screen {
    let mut screen = Screen::open(
        f.command(&f.project)
            .env("TERM", "xterm-256color")
            .arg("tui"),
    );
    screen.send("4");
    screen.wait_for("Task center · Page 1");
    screen
}

#[test]
fn ordinary_tasks_can_follow_events_but_cannot_request_cancellation() {
    let fixture = incomplete_read(true);
    let mut screen = Screen::open(fixture.cli().arg("tui"));
    screen.send("4");
    screen.wait_for("Task center · Page 1");
    screen.wait_for("Observe · nonterminal · seq 1");
    screen.wait_for("incomplete-run");
    screen.send("c");
    screen.wait_for("Only nonterminal Control tasks can be cancelled");
    screen.send("f");
    screen.wait_for("METADATA ONLY");
    screen.wait_for("Following · seq 1 · waiting for events");
    screen.send("\x1b");
    screen.wait_for("Task center · Page 1");
    screen.send("2");
    screen.wait_for("f Follow");
    screen.close("q");
}

#[test]
fn a_selected_answer_is_fetched_only_while_the_session_remains_local() {
    let f = Fixture::new();
    let mut control = f.control();
    let session = control.session();
    let run = control.start(&submit(&session), false);
    control.terminal(&session, &run, "completed");
    control.close();
    f.wait_for_idle();
    let mut screen = open(&f);
    screen.wait_for("Control · completed · seq");
    screen.wait_for("Session   Runtime control");
    screen.send("\r");
    screen.wait_for("answer-marker");
    screen.wait_for("Task answer · Esc to return");
    screen.send("\x1b");
    screen.wait_for("Task center · Page 1");
    screen.wait_for("Tasks refreshed");
    f.attach_owner(&session);
    screen.send("\r");
    screen.wait_for("Task unavailable");
    screen.send("g");
    screen.wait_for("No tasks here");
    screen.close("q");
}

#[test]
fn a_new_terminal_can_decline_then_confirm_cancel_for_a_detached_worker() {
    let f = Fixture::new();
    let (server, gate) = LocalResponses::start_gated(final_stream("never released"));
    let mut first = f.model(server.endpoint());
    let session = first.session();
    let mut task = submit(&session);
    task.as_object_mut().unwrap().remove("read_path");
    let run = first.start(&task, false);
    gate.wait_for_request();
    first.close();
    let mut screen = open(&f);
    screen.wait_for("Control · nonterminal");
    screen.send("c");
    screen.wait_for("Cancel task?");
    screen.send("n");
    screen.wait_for("Cancelled · no action taken");
    let mut next = f.control();
    assert_eq!(
        next.data(&scoped("result", &session, &run))["status"],
        "nonterminal"
    );
    screen.send("c");
    screen.wait_for("Cancel task?");
    screen.send("y");
    screen.wait_for("Cancellation requested");
    next.terminal(&session, &run, "cancelled");
    next.close();
    drop(gate);
    assert_eq!(server.finish().len(), 1);
    screen.send("g");
    screen.wait_for("Control · cancelled");
    screen.close("q");
}

#[test]
fn page_keys_and_selection_use_the_task_order_across_sessions() {
    let f = Fixture::new();
    for number in 0..21 {
        observed(
            &f,
            &format!("task-{number:02}"),
            &format!("Session {number:02}"),
            number + 1,
        );
    }
    let mut screen = open(&f);
    screen.wait_for("Run       task-20");
    screen.send("j");
    screen.wait_for("Run       task-19");
    screen.send("]");
    screen.wait_for("Task center · Page 2");
    screen.wait_for("Run       task-00");
    screen.send("[");
    screen.wait_for("Task center · Page 1");
    screen.wait_for("Run       task-20");
    screen.send("l");
    screen.wait_for("Task center · Page 2");
    screen.send("f");
    screen.wait_for("Following · seq 0 · waiting for events");
    // Wait for a standalone Escape to expire. The next key must work
    // even while the decoder is guarding against a delayed paste prefix.
    screen.send("\x1b");
    screen.wait_for("Task center · Page 2");
    screen.send("h");
    screen.wait_for("Task center · Page 1");
    screen.wait_for("Run       task-20");
    screen.send("l");
    screen.wait_for("Task center · Page 2");
    screen.wait_for("Run       task-00");
    screen.send("g");
    screen.wait_for("Task center · Page 1");
    screen.wait_for("Run       task-20");
    screen.close("q");
}
