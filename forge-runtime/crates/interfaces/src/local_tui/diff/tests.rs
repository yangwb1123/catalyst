use super::*;
use serde_json::json;

fn plain(line: &str) -> String {
    [RESET, CYAN, DIM, RED, GREEN, AMBER]
        .iter()
        .fold(line.to_owned(), |s, code| s.replace(code, ""))
}

fn display(patch: &str, cols: usize) -> Vec<String> {
    let show = json!({"patch":patch});
    let output = lines(&show, cols);
    for row in &output {
        let raw = plain(row);
        assert!(!raw.chars().any(char::is_control), "{raw:?}");
        assert!(text::width(&raw) <= cols, "{cols} {raw:?}");
    }
    output.iter().map(|line| plain(line)).collect()
}

#[test]
fn side_by_side_preserves_alignment_and_restarts_line_numbers() {
    let patch = "diff --git a/before/n b/after/n\n@@ -18,4 +21,3 @@\n \
        one\n-two\n-three\n+new\n end\n@@ -100 +111 @@\n-A\n+B\n";
    let rows = display(patch, 95);
    let pair = |left: &str, right: &str| {
        rows.iter().any(|row| {
            row.split_once('│')
                .is_some_and(|(a, b)| a.trim() == left && b.trim() == right)
        })
    };
    assert!(pair("BEFORE", "AFTER"));
    assert!(pair("18   one", "21   one"));
    assert!(pair("19 - two", "22 + new"));
    assert!(pair("20 - three", ""));
    assert!(pair("21   end", "23   end"));
    assert!(pair("100 - A", "111 + B"));
}

#[test]
fn preserves_empty_code_and_sign_like_content_even_at_narrow_widths() {
    let patch = "@@ -9,3 +9,4 @@\n--- old\n+++ new\n+\n+added\n+other\n";
    for cols in [8, 16, 48, 75] {
        let rows = display(patch, cols);
        assert!(rows.iter().all(|line| !line.contains('│')));
        assert!(
            rows.iter()
                .any(|line| line.trim_end().ends_with("+ ++ new"))
        );
        assert!(rows.iter().any(|line| line.trim_end().ends_with('+')));
        assert!(rows.iter().any(|line| line.ends_with("+ added")));
    }
}

#[test]
fn independent_hunks_and_new_file_metadata_stay_visible() {
    let patch = "diff --git a/before/x b/before/x\ndeleted file mode 100644\n\
        @@ -3 +0,0 @@\n-old\n\
        diff --git a/after/y b/after/y\nnew file mode 100755\n@@ -0,0 +1 @@\n+new\n";
    let rows = display(patch, 110);
    assert!(
        rows.iter()
            .any(|line| line.contains("deleted file mode 100644"))
    );
    assert!(
        rows.iter()
            .any(|line| line.contains("new file mode 100755"))
    );
    assert!(
        rows.iter()
            .any(|line| line.contains("1 + new") && !line.contains("old"))
    );
    assert!(
        rows.iter()
            .any(|line| line.contains("3 - old") && !line.contains("new"))
    );
}

#[test]
fn wraps_unicode_escapes_controls_and_preserves_carriage_returns() {
    let long = "项目".repeat(100);
    let patch = format!(
        "diff --git a/before/\x1b[2J b/after/\x1b[2J\n@@ -1 +1 @@ \u{202e}\n\
        -text\r\n\\ No newline at end of file\n+{long}\u{009b}\x1b]8;;\x07\n"
    );
    for width in [20, 74, 76, 120] {
        let output = display(&patch, width).join("");
        assert_eq!(output.matches('项').count(), 100);
        assert!(!output.contains('\u{202e}'));
        assert!(output.contains("text\\r"));
    }
    assert!(
        display(&patch, 120)
            .join("")
            .contains("No newline at end of file")
    );
}

#[test]
fn path_labels_require_equal_relative_names_and_decode_utf8() {
    let raw = r#""a/before/\346\265\213\350\257\225" "b/after/\346\265\213\350\257\225""#;
    assert_eq!(file_name(raw), "测试");
    let spaces = "a/before/a b/after/c b/after/a b/after/c";
    assert_eq!(file_name(spaces), "a b/after/c");
    let changed = "a/before/from b/after/to";
    assert_eq!(file_name(changed), changed);
}

#[test]
fn binary_and_missing_previews_are_explicit_and_hide_payloads() {
    let bin = "diff --git a/after/data b/after/data\nGIT binary patch\nliteral 7\nsecret\n\n\
        diff --git a/after/n b/after/n\n@@ -0,0 +1 @@\n+after\n";
    let binary = json!({"patch":bin});
    assert!(
        display(bin, 100)
            .iter()
            .any(|row| row.contains("1 + after"))
    );
    let encoded = json!({"patch_base64":"secret", "files":[{"path":"abc"}]});
    for show in [&binary, &encoded, &Value::Null] {
        assert!(is_partial(show));
        let rendered = lines(show, 100).join("");
        assert!(rendered.contains("Partial preview"));
        assert!(!rendered.contains("secret"));
    }
    assert!(!is_partial(&json!({"patch":""})));
    assert!(display("", 40).join("").contains("No changes"));
}

#[test]
fn truncation_requires_cli_inspection_and_stops_at_a_record_boundary() {
    for input in [
        "界".repeat(3_000_000),
        "+a\n".repeat(MAX_ROWS + 1),
        format!("{}\n", "x".repeat(1024)).repeat(MAX_BYTES / 1024),
    ] {
        let show = json!({"patch":format!("@@ -0,0 +1 @@\n{input}\n+tail sentinel\n")});
        assert!(is_partial(&show));
        let output = lines(&show, 100);
        assert!(output[0].contains("truncated"));
        assert!(!output.join("").contains("tail sentinel"));
    }
}

#[test]
fn literal_escapes_and_invisible_changes_are_visibly_different() {
    assert_eq!(super::visible("a\\tb"), r"a\\tb");
    assert_eq!(super::visible("a\tb"), r"a\tb");
    assert_eq!(super::visible("a  \r"), r"a\x20\x20\r");
    assert_ne!(super::visible("x\\r"), super::visible("x\r"));
}
