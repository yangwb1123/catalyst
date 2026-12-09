use super::{Error, RemoteClient, RemoteCommand, RemoteError, Value, required_idempotency_key};

const MAX_CONSENT_IDEMPOTENCY_KEY_BYTES: usize = 128;

pub(super) fn preflight(
    command: &RemoteCommand,
    idempotency_key: Option<&str>,
) -> Result<(), RemoteError> {
    required_consent_idempotency_key(idempotency_key)?;
    match command {
        RemoteCommand::ExecutionConsentGrant {
            conversation_id,
            expected_project_id,
            expected_profile_id,
            expected_profile_sha256,
            expires_at_ms,
            ..
        } => {
            super::super::validation::validate_conversation_id(conversation_id)?;
            super::super::execution_consent_mutation::build_grant_request(
                expected_project_id,
                expected_profile_id,
                expected_profile_sha256,
                *expires_at_ms,
            )?;
        }
        RemoteCommand::ExecutionConsentRevoke { grant_id } => {
            super::super::validation::validate_entity_id(grant_id, "execution consent grant")?;
        }
        _ => unreachable!("execution-consent mutation was classified before preflight"),
    }
    Ok(())
}

pub(super) async fn execute(
    client: &RemoteClient,
    command: &RemoteCommand,
    idempotency_key: Option<&str>,
) -> Result<Value, Box<dyn Error>> {
    preflight(command, idempotency_key)?;
    match command {
        RemoteCommand::ExecutionConsentGrant {
            conversation_id,
            expected_project_id,
            expected_profile_id,
            expected_profile_sha256,
            expires_at_ms,
            instance_id,
            instance_view,
        } => {
            grant(
                client,
                idempotency_key,
                GrantArgs {
                    conversation_id,
                    expected_project_id,
                    expected_profile_id,
                    expected_profile_sha256,
                    expires_at_ms: *expires_at_ms,
                    instance_id: instance_id.as_deref(),
                    instance_view: instance_view.as_deref(),
                },
            )
            .await
        }
        RemoteCommand::ExecutionConsentRevoke { grant_id } => {
            revoke(client, idempotency_key, grant_id).await
        }
        _ => unreachable!("execution-consent mutation was classified before dispatch"),
    }
}

struct GrantArgs<'a> {
    conversation_id: &'a str,
    expected_project_id: &'a str,
    expected_profile_id: &'a str,
    expected_profile_sha256: &'a str,
    expires_at_ms: u64,
    instance_id: Option<&'a str>,
    instance_view: Option<&'a str>,
}

async fn grant(
    client: &RemoteClient,
    idempotency_key: Option<&str>,
    args: GrantArgs<'_>,
) -> Result<Value, Box<dyn Error>> {
    let key = required_consent_idempotency_key(idempotency_key)?;
    let request = super::super::execution_consent_mutation::build_grant_request(
        args.expected_project_id,
        args.expected_profile_id,
        args.expected_profile_sha256,
        args.expires_at_ms,
    )?;
    super::consent::ensure_execution_consent_instance_projection(
        client,
        args.conversation_id,
        args.instance_id,
        args.instance_view,
    )
    .await?;
    let (status, response) = client
        .grant_execution_consent(args.conversation_id, key, &request)
        .await?;
    super::super::execution_consent_mutation::validate_grant_response(status, &response, &request)?;
    Ok(response)
}

async fn revoke(
    client: &RemoteClient,
    idempotency_key: Option<&str>,
    grant_id: &str,
) -> Result<Value, Box<dyn Error>> {
    let key = required_consent_idempotency_key(idempotency_key)?;
    let (status, response) = client.revoke_execution_consent(grant_id, key).await?;
    super::super::execution_consent_mutation::validate_revoke_response(
        status, &response, grant_id,
    )?;
    Ok(response)
}

fn required_consent_idempotency_key(key: Option<&str>) -> Result<&str, RemoteError> {
    let key = required_idempotency_key(key)?;
    if key.len() > MAX_CONSENT_IDEMPOTENCY_KEY_BYTES {
        return Err(RemoteError(
            "execution-consent idempotency key exceeds 128 bytes".into(),
        ));
    }
    Ok(key)
}
