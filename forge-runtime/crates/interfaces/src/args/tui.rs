use std::collections::VecDeque;

#[derive(Debug, Default, Eq, PartialEq)]
pub struct TuiOptions {
    pub model: Option<String>,
    pub dev: bool,
    pub accept: bool,
}

pub(super) fn parse(tokens: &mut VecDeque<String>) -> Result<TuiOptions, String> {
    let mut opts = TuiOptions::default();
    while let Some(option) = tokens.pop_front() {
        match option.as_str() {
            "--dev" if !opts.dev => opts.dev = true,
            "--accept" if !opts.accept => opts.accept = true,
            "--model" if opts.model.is_none() => {
                let name = tokens.pop_front().filter(|s| {
                    !s.starts_with('-')
                        && !s.trim().is_empty()
                        && s.len() <= 128
                        && !s.chars().any(char::is_control)
                });
                opts.model = Some(name.ok_or("tui expects a valid --model name")?);
            }
            _ => return Err("usage: [-C PATH] tui [--model MODEL] [--dev [--accept]]".into()),
        }
    }
    if opts.accept && !opts.dev {
        return Err("tui --accept requires --dev".into());
    }
    Ok(opts)
}

#[cfg(test)]
mod tests {
    use crate::args::{Command, TuiOptions, parse_tokens};
    #[test]
    fn local_terminal_has_explicit_scope_and_execution_modes() {
        for input in [
            "-C . tui --accept",
            "--json -C . tui",
            "--group id tui",
            "-C . tui --dev --dev",
            "-C . tui --model --dev",
            "-C . tui --session s",
            "--idempotency-key x -C . tui",
            "tui --model",
        ] {
            assert!(
                parse_tokens(input.split_whitespace().map(String::from)).is_err(),
                "{input}"
            );
        }
        let current = parse_tokens(["tui"].map(String::from)).unwrap();
        assert_eq!(current.project.as_deref(), Some(std::path::Path::new(".")));
        let cli = parse_tokens(
            ["-C", ".", "tui", "--dev", "--model", "local", "--accept"].map(String::from),
        )
        .unwrap();
        assert_eq!(
            cli.command,
            Command::Tui(TuiOptions {
                dev: true,
                model: Some("local".into()),
                accept: true
            })
        );
        assert_eq!(
            parse_tokens(["-C", ".", "tui"].map(String::from))
                .unwrap()
                .command,
            Command::Tui(TuiOptions::default())
        );
        assert!(matches!(
            parse_tokens(["--workspace", ".", "tui", "test"].map(String::from))
                .unwrap()
                .command,
            Command::Demo(_)
        ));
    }
}
