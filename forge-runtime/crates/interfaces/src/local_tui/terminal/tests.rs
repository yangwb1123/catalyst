use super::{Input, Key};
use std::time::Duration;

fn keys(input: &[u8]) -> Vec<Key> {
    let mut decoder = Input::default();
    let mut output = Vec::new();
    for byte in input {
        decoder.feed(std::slice::from_ref(byte));
        while let Some(key) = decoder.pop() {
            output.push(key);
        }
    }
    output
}

#[test]
fn ordinary_keys_and_multibyte_scalars_survive_arbitrary_read_boundaries() {
    assert_eq!(
        keys("测试é🌍\r\t\x7f\x03\x04".as_bytes()),
        [
            Key::Char('测'),
            Key::Char('试'),
            Key::Char('é'),
            Key::Char('🌍'),
            Key::Enter,
            Key::Tab,
            Key::Backspace,
            Key::Ctrl('c'),
            Key::Ctrl('d')
        ]
    );
    assert_eq!(
        keys(b"\x80\xe0a\xff\xff\xc3\xa9"),
        [Key::Char('a'), Key::Char('é')]
    );
}

#[test]
fn navigation_consumes_unknown_escape_sequences_without_leaking_shortcuts() {
    assert_eq!(
        keys(b"\x1b[A\x1bOB\x1b[C\x1b[D\x1b[Z\x1b[H\x1bOF\x1b[3~\x1b[5~\x1b[6~"),
        [
            Key::Up,
            Key::Down,
            Key::Right,
            Key::Left,
            Key::BackTab,
            Key::Home,
            Key::End,
            Key::Delete,
            Key::PageUp,
            Key::PageDown,
        ]
    );
    assert_eq!(
        keys(b"\x1b[1;2D\x1b]0;ayq\x07\x1b[123456789123456789a\x1bPq\x1b\\z"),
        [Key::Char('z')]
    );
}

#[test]
fn escape_wait_is_bounded_and_does_not_swallow_the_next_key() {
    let mut decoder = Input::default();
    decoder.feed(b"\x1b");
    assert!(decoder.wait(Duration::from_secs(1)) <= Duration::from_millis(40));
    assert_eq!(decoder.wait(Duration::ZERO), Duration::ZERO);
    std::thread::sleep(Duration::from_millis(45));
    assert_eq!(decoder.expire(), Some(Key::Esc));
    assert_eq!(decoder.expire(), None);
    assert_eq!(keys(b"\x1bq"), [Key::Esc, Key::Char('q')]);
    assert_eq!(
        keys(b"\x1b[12;\x03\x1b]0;partial\x03q"),
        [Key::Ctrl('c'), Key::Ctrl('c'), Key::Char('q')]
    );
}

#[test]
fn paste_is_one_text_event_even_when_it_contains_controls_and_shortcuts() {
    assert_eq!(
        keys("\x1b[200~ay\r\n确认\r\t\x03\x1b[2xq\x1b[201~x".as_bytes()),
        [Key::Paste("ay\n确认\n\t[2xq".into()), Key::Char('x')]
    );
    assert_eq!(keys(b"\x1b[200~ay\r\xff\x1b[201~x"), [Key::Char('x')]);
}

#[test]
fn oversized_paste_drains_through_its_terminator() {
    let mut decoder = Input::default();
    decoder.feed(b"\x1b[200~");
    for _ in 0..65 {
        decoder.feed(&[b'a'; 4096]);
        assert_eq!(decoder.pop(), None);
    }
    decoder.feed(b"ay\r\x03\x1b[201~z");
    assert_eq!(decoder.pop(), Some(Key::Char('z')));
    assert_eq!(decoder.pop(), None);
}
