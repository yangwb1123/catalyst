use std::collections::VecDeque;

use crate::args::{Command, next_value, require_empty, usage};

use super::{RemoteCommand, parse_safe_integer_u64};

#[derive(Default)]
struct InstanceOptions {
    instance_id: Option<String>,
    instance_view: Option<String>,
}

#[derive(Default)]
struct GrantOptions {
    expected_project_id: Option<String>,
    expected_profile_id: Option<String>,
    expected_profile_sha256: Option<String>,
    expires_at_ms: Option<u64>,
    confirmed: bool,
    instance: InstanceOptions,
}

pub(super) fn parse(tokens: &mut VecDeque<String>) -> Result<Command, String> {
    match tokens.pop_front().as_deref() {
        Some("preview") => parse_preview(tokens),
        Some("grant") => parse_grant(tokens),
        Some("revoke") => parse_revoke(tokens),
        Some(value) => Err(format!(
            "unknown remote execution-consent command '{value}'\n\n{}",
            usage()
        )),
        None => Err(format!(
            "remote execution-consent command is required\n\n{}",
            usage()
        )),
    }
}

fn parse_preview(tokens: &mut VecDeque<String>) -> Result<Command, String> {
    let conversation_id = path_identifier(tokens, "remote execution-consent preview")?;
    let instance = parse_instance_options(tokens, "preview")?;
    Ok(Command::Remote(RemoteCommand::ExecutionConsentPreview {
        conversation_id,
        instance_id: instance.instance_id,
        instance_view: instance.instance_view,
    }))
}

fn parse_grant(tokens: &mut VecDeque<String>) -> Result<Command, String> {
    let conversation_id = path_identifier(tokens, "remote execution-consent grant")?;
    let mut options = GrantOptions::default();
    while let Some(option) = tokens.pop_front() {
        options.accept(&option, tokens)?;
    }
    options.finish(conversation_id).map(Command::Remote)
}

fn parse_revoke(tokens: &mut VecDeque<String>) -> Result<Command, String> {
    let grant_id = path_identifier(tokens, "remote execution-consent revoke")?;
    require_empty(tokens)?;
    Ok(Command::Remote(RemoteCommand::ExecutionConsentRevoke {
        grant_id,
    }))
}

fn parse_instance_options(
    tokens: &mut VecDeque<String>,
    operation: &str,
) -> Result<InstanceOptions, String> {
    let mut options = InstanceOptions::default();
    while let Some(option) = tokens.pop_front() {
        if !options.accept(&option, tokens)? {
            return Err(invalid_option(operation, &option));
        }
    }
    options.finish(operation)?;
    Ok(options)
}

impl InstanceOptions {
    fn accept(&mut self, option: &str, tokens: &mut VecDeque<String>) -> Result<bool, String> {
        match option {
            "--instance" if self.instance_id.is_none() => {
                self.instance_id = Some(parse_instance_id(tokens)?);
            }
            "--instance" => return Err("--instance was specified more than once".into()),
            "--instance-view" if self.instance_view.is_none() => {
                self.instance_view = Some(next_value(tokens, "--instance-view")?);
            }
            "--instance-view" => {
                return Err("--instance-view was specified more than once".into());
            }
            _ => return Ok(false),
        }
        Ok(true)
    }

    fn finish(&self, operation: &str) -> Result<(), String> {
        if self.instance_view.is_some() && self.instance_id.is_none() {
            return Err(format!(
                "remote execution-consent {operation} --instance-view requires --instance\n\n{}",
                usage()
            ));
        }
        Ok(())
    }
}

impl GrantOptions {
    fn accept(&mut self, option: &str, tokens: &mut VecDeque<String>) -> Result<(), String> {
        match option {
            "--expected-project-id" if self.expected_project_id.is_none() => {
                self.expected_project_id = Some(body_identifier(tokens, option)?);
            }
            "--expected-profile-id" if self.expected_profile_id.is_none() => {
                self.expected_profile_id = Some(body_identifier(tokens, option)?);
            }
            "--expected-profile-sha256" if self.expected_profile_sha256.is_none() => {
                self.expected_profile_sha256 = Some(profile_digest(tokens)?);
            }
            "--expires-at-ms" if self.expires_at_ms.is_none() => {
                self.expires_at_ms = Some(positive_safe_integer(tokens, option)?);
            }
            "--confirm-execution-profile" if !self.confirmed => self.confirmed = true,
            "--confirm-execution-profile" => {
                return Err("--confirm-execution-profile was specified more than once".into());
            }
            value if self.instance.accept(value, tokens)? => {}
            value if is_grant_value_option(value) => {
                return Err(format!("{value} was specified more than once"));
            }
            value => return Err(invalid_option("grant", value)),
        }
        Ok(())
    }

    fn finish(self, conversation_id: String) -> Result<RemoteCommand, String> {
        self.instance.finish("grant")?;
        if !self.confirmed {
            return Err(required("--confirm-execution-profile"));
        }
        Ok(RemoteCommand::ExecutionConsentGrant {
            conversation_id,
            expected_project_id: self
                .expected_project_id
                .ok_or_else(|| required("--expected-project-id"))?,
            expected_profile_id: self
                .expected_profile_id
                .ok_or_else(|| required("--expected-profile-id"))?,
            expected_profile_sha256: self
                .expected_profile_sha256
                .ok_or_else(|| required("--expected-profile-sha256"))?,
            expires_at_ms: self
                .expires_at_ms
                .ok_or_else(|| required("--expires-at-ms"))?,
            instance_id: self.instance.instance_id,
            instance_view: self.instance.instance_view,
        })
    }
}

fn path_identifier(tokens: &mut VecDeque<String>, label: &str) -> Result<String, String> {
    let value = next_value(tokens, label)?;
    validate_identifier(&value, label)?;
    Ok(value)
}

fn body_identifier(tokens: &mut VecDeque<String>, option: &str) -> Result<String, String> {
    let value = next_value(tokens, option)?;
    validate_identifier(&value, option)?;
    Ok(value)
}

fn validate_identifier(value: &str, label: &str) -> Result<(), String> {
    if value.trim().is_empty()
        || value.len() > 128
        || value.chars().any(char::is_control)
        || value.contains('/')
    {
        return Err(format!("{label} identifier is invalid\n\n{}", usage()));
    }
    Ok(())
}

fn parse_instance_id(tokens: &mut VecDeque<String>) -> Result<String, String> {
    let value = next_value(tokens, "--instance")?;
    crate::client_instance_session_scope::validate_instance_id(&value)
        .map_err(|error| format!("invalid --instance '{value}': {error}\n\n{}", usage()))?;
    Ok(value)
}

fn profile_digest(tokens: &mut VecDeque<String>) -> Result<String, String> {
    let digest = next_value(tokens, "--expected-profile-sha256")?;
    if digest.len() != 64
        || !digest
            .bytes()
            .all(|byte| byte.is_ascii_digit() || (b'a'..=b'f').contains(&byte))
    {
        return Err(format!(
            "--expected-profile-sha256 must be a 64-character lowercase SHA-256 digest\n\n{}",
            usage()
        ));
    }
    Ok(digest)
}

fn positive_safe_integer(tokens: &mut VecDeque<String>, option: &str) -> Result<u64, String> {
    let value = next_value(tokens, option)?;
    let parsed = parse_safe_integer_u64(&value, option)?;
    if parsed == 0 {
        return Err(format!("{option} must be positive\n\n{}", usage()));
    }
    Ok(parsed)
}

fn is_grant_value_option(value: &str) -> bool {
    matches!(
        value,
        "--expected-project-id"
            | "--expected-profile-id"
            | "--expected-profile-sha256"
            | "--expires-at-ms"
    )
}

fn invalid_option(operation: &str, option: &str) -> String {
    format!(
        "invalid remote execution-consent {operation} option '{option}'\n\n{}",
        usage()
    )
}

fn required(option: &str) -> String {
    format!(
        "remote execution-consent grant requires {option}\n\n{}",
        usage()
    )
}
