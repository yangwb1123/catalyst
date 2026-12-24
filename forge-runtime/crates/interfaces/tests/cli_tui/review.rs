use super::{Fixture, Screen};
use std::{fs, path::Path};

#[test]
fn keyboard_review_requires_confirmation_and_reverses_only_the_selected_patch() {
    let fixture = Fixture::with_git();
    let index = fixture.project.path().join(".git/index");
    let before = fs::read(&index).unwrap();
    let checkpoint = fixture.query(&["changes", "start"]);
    let workspace = Path::new(checkpoint["workspace"].as_str().unwrap());
    fs::write(workspace.join("note.txt"), "proposed text\n").unwrap();

    let mut screen = Screen::open(fixture.cli().args(["tui", "--dev"]));
    screen.send("3");
    screen.wait_for("pending");
    screen.send("\r");
    screen.wait_for("proposed text");
    screen.send("a");
    screen.wait_for("Apply patch?");
    screen.send("\x1b[200~y\x1b[201~");
    screen.wait_for("Cancelled");
    screen.send("a");
    screen.wait_for("Apply patch?");
    assert_eq!(fixture.note(), "original text\n");
    screen.send("y");
    screen.wait_for("Applied");
    assert_eq!(fixture.note(), "proposed text\n");
    screen.send("u");
    screen.wait_for("Undo patch?");
    assert_eq!(fixture.note(), "proposed text\n");
    screen.send("y");
    screen.wait_for("Undone");
    assert_eq!(fixture.note(), "original text\n");
    screen.close("q");
    assert_eq!(fs::read(index).unwrap(), before);
}

#[test]
fn binary_previews_and_read_only_terminals_never_offer_confirmation() {
    let fixture = Fixture::with_git();
    let checkpoint = fixture.query(&["changes", "start"]);
    let workspace = Path::new(checkpoint["workspace"].as_str().unwrap());
    fs::write(workspace.join("note.txt"), "updated text\n").unwrap();
    let mut screen = Screen::open(fixture.cli().arg("tui"));
    screen.send("3");
    screen.wait_for("pending");
    screen.send("\r");
    screen.wait_for("updated text");
    screen.send("a");
    screen.wait_for("Start tui --dev");
    screen.close("q");
    fs::write(workspace.join("note.txt"), b"\0binary\0").unwrap();
    let mut dev = Screen::open(fixture.cli().args(["tui", "--dev"]));
    dev.send("3");
    dev.wait_for("pending");
    dev.send("\r");
    dev.wait_for("Partial preview");
    dev.send("a");
    dev.wait_for("Incomplete preview");
    dev.close("q");
    assert_eq!(fixture.note(), "original text\n");
}
