use forge_runtime_domain::{
    CURRENT_AGENT_TOOLSET_VERSION, LocalIntentRunProfile, MAX_LOCAL_INTENT_RUN_PROFILE_BYTES,
    RunExecution, RunLimits, RunProvider, WorkspaceIdentity,
};
use sha2::{Digest, Sha256};

fn profile() -> LocalIntentRunProfile {
    LocalIntentRunProfile {
        v: 1,
        profile_id: "read-v1".into(),
        execution: RunExecution {
            provider: RunProvider::DeterministicRead {
                path: "README.md".into(),
            },
            system_prompt: "Read the declared file.".into(),
            allowed_read_paths: vec!["README.md".into()],
            limits: RunLimits::default(),
        },
    }
}

#[test]
fn exact_canonical_bytes_and_optional_lf_have_one_digest() {
    let value = profile();
    let bytes = value.to_bytes().expect("canonical profile");
    let expected = serde_json::to_vec(&value).expect("serde encoding");
    assert_eq!(bytes, expected);
    let with_lf = [bytes.as_slice(), b"\n"].concat();
    for input in [bytes.as_slice(), with_lf.as_slice()] {
        let decoded = LocalIntentRunProfile::from_bytes(input).expect("exact profile");
        assert_eq!(decoded, value);
        assert_eq!(
            decoded.digest().expect("digest"),
            <[u8; 32]>::from(Sha256::digest(&bytes))
        );
    }
    let mut changed = value.clone();
    changed.execution.system_prompt.push('!');
    assert_ne!(
        changed.digest().expect("changed digest"),
        value.digest().expect("digest")
    );
}

#[test]
fn noncanonical_and_unrecognized_nested_inputs_are_rejected() {
    let bytes = profile().to_bytes().expect("canonical profile");
    let text = String::from_utf8(bytes.clone()).expect("UTF-8");
    let reordered = text.replacen(
        "{\"v\":1,\"profile_id\":\"read-v1\",",
        "{\"profile_id\":\"read-v1\",\"v\":1,",
        1,
    );
    let unknown = text.replacen(
        "\"path\":\"README.md\"",
        "\"path\":\"README.md\",\"hidden\":true",
        1,
    );
    let duplicate = text.replacen(
        "\"path\":\"README.md\"",
        "\"path\":\"README.md\",\"path\":\"README.md\"",
        1,
    );
    let unknown_limit = text.replacen("\"max_turns\":8", "\"max_turns\":8,\"hidden\":1", 1);
    for input in [
        format!(" {text}"),
        format!("{text} "),
        format!("{text}\n\n"),
        format!("{text}{{}}"),
        reordered,
        unknown,
        duplicate,
        unknown_limit,
    ] {
        assert!(
            LocalIntentRunProfile::from_bytes(input.as_bytes()).is_err(),
            "{input}"
        );
    }
}

#[test]
fn profile_version_identifier_and_byte_limits_fail_closed() {
    let mut value = profile();
    value.v = 2;
    assert!(value.validate().is_err());
    for id in [
        String::new(),
        " read-v1".into(),
        "a\nb".into(),
        "a".repeat(129),
    ] {
        value = profile();
        value.profile_id = id;
        assert!(value.to_bytes().is_err());
    }
    value = profile();
    value.execution.system_prompt = "汉".repeat(MAX_LOCAL_INTENT_RUN_PROFILE_BYTES / 2);
    assert!(value.validate().is_err());
    assert!(
        LocalIntentRunProfile::from_bytes(&vec![b' '; MAX_LOCAL_INTENT_RUN_PROFILE_BYTES + 2])
            .is_err()
    );
}

#[test]
fn deterministic_paths_cannot_escape_or_expand_the_declared_read() {
    for path in [
        "/etc/passwd",
        "../README.md",
        "./README.md",
        "a//b",
        "a/../b",
        "a\\b",
        "a\nb",
        "",
    ] {
        let mut value = profile();
        value.execution.provider = RunProvider::DeterministicRead { path: path.into() };
        value.execution.allowed_read_paths = vec![path.into()];
        assert!(value.validate().is_err(), "{path}");
    }
    let mut value = profile();
    value.execution.allowed_read_paths.push("secret.txt".into());
    assert!(value.validate().is_err());
    value.execution.allowed_read_paths.clear();
    assert!(value.validate().is_err());
}

#[test]
fn supported_agent_requires_exact_toolset_identity_and_destination() {
    let mut value = profile();
    value.execution.allowed_read_paths.clear();
    value.execution.provider = agent("https://api.openai.com/v1");
    assert!(value.validate().is_ok());
    value.execution.provider = agent("http://127.0.0.1:8080/v1");
    assert!(value.validate().is_ok());
    for endpoint in [
        "http://example.com/v1",
        "https://u:p@example.com/v1",
        "https://example.com/v1?a=b",
        "https://example.com/v1#x",
        "https://example.com/other",
        "https://example.com:8080/v1",
        "https://exam\nple.com/v1",
    ] {
        value.execution.provider = agent(endpoint);
        assert!(value.validate().is_err());
    }
    value.execution.provider = agent("https://api.openai.com/v1");
    if let RunProvider::OpenAiAgent {
        workspace_identity, ..
    } = &mut value.execution.provider
    {
        *workspace_identity = None;
    }
    assert!(value.validate().is_err());
    value.execution.provider = RunProvider::OpenAiResponses {
        endpoint: "https://api.openai.com/v1".into(),
        model: "model".into(),
    };
    assert!(value.validate().is_err());
}

fn agent(endpoint: &str) -> RunProvider {
    RunProvider::OpenAiAgent {
        endpoint: endpoint.into(),
        model: "model".into(),
        dev: false,
        toolset_version: CURRENT_AGENT_TOOLSET_VERSION,
        workspace_identity: Some(WorkspaceIdentity::Unix {
            device: 1,
            inode: 2,
        }),
    }
}

#[test]
fn zero_tool_budget_is_safe_but_empty_execution_controls_are_rejected() {
    let mut value = profile();
    value.execution.limits.max_tool_calls = 0;
    assert!(value.validate().is_ok());
    for limits in [
        RunLimits {
            max_turns: 0,
            ..RunLimits::default()
        },
        RunLimits {
            max_model_events: 0,
            ..RunLimits::default()
        },
        RunLimits {
            max_model_output_bytes: 0,
            ..RunLimits::default()
        },
        RunLimits {
            max_tool_output_bytes: 0,
            ..RunLimits::default()
        },
        RunLimits {
            max_output_tokens_per_turn: 0,
            ..RunLimits::default()
        },
    ] {
        value.execution.limits = limits;
        assert!(value.validate().is_err());
    }
    value = profile();
    value.execution.system_prompt.clear();
    assert!(value.validate().is_err());
}

#[test]
fn execution_limits_bound_cost_output_and_worst_case_journal_expansion() {
    let mut value = profile();
    for limits in [
        RunLimits {
            max_turns: 65,
            ..RunLimits::default()
        },
        RunLimits {
            max_tool_calls: 257,
            ..RunLimits::default()
        },
        RunLimits {
            max_output_tokens_per_turn: 32_769,
            ..RunLimits::default()
        },
        RunLimits {
            max_model_events: 4_097,
            ..RunLimits::default()
        },
        RunLimits {
            max_model_output_bytes: 256 * 1024 + 1,
            ..RunLimits::default()
        },
        RunLimits {
            max_tool_output_bytes: 128 * 1024 + 1,
            ..RunLimits::default()
        },
        RunLimits {
            max_tool_calls: 256,
            ..RunLimits::default()
        },
    ] {
        value.execution.limits = limits;
        assert!(value.validate().is_err());
    }
    value.execution.limits = RunLimits {
        max_turns: 64,
        max_tool_calls: 256,
        max_tool_output_bytes: (32 * 1024 * 1024) / (256 * 12),
        max_model_output_bytes: 256 * 1024,
        max_model_events: 4_096,
        max_output_tokens_per_turn: 32_768,
    };
    assert!(value.validate().is_ok());
    value.execution.limits.max_tool_output_bytes += 1;
    assert!(value.validate().is_err());
}
