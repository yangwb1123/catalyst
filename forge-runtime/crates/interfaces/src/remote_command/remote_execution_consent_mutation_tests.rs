use serde_json::json;

use super::*;

const DIGEST: &str = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";

fn request() -> GrantExecutionConsentRequest {
    build_grant_request("project-1", "profile-1", DIGEST, 2_000).unwrap()
}

fn grant_response(replayed: bool) -> Value {
    json!({
        "grant": {
            "grant_id": "project-consent-1",
            "project_id": "project-1",
            "profile_id": "profile-1",
            "profile_sha256": DIGEST,
            "granted_at_ms": 1_000,
            "expires_at_ms": 2_000
        },
        "replayed": replayed
    })
}

fn revoke_response(replayed: bool) -> Value {
    json!({
        "revocation": {
            "event_id": "project-consent-event-2",
            "grant_id": "project-consent-1",
            "revoked_at_ms": 3_000
        },
        "replayed": replayed
    })
}

#[test]
fn grant_request_serializes_the_exact_confirmation_contract() {
    assert_eq!(
        serde_json::to_value(request()).unwrap(),
        json!({
            "confirm_execution_profile": true,
            "expected_project_id": "project-1",
            "expected_profile_id": "profile-1",
            "expected_profile_sha256": DIGEST,
            "expires_at_ms": 2_000
        })
    );
}

#[test]
fn grant_request_rejects_invalid_bindings() {
    assert!(build_grant_request("", "profile-1", DIGEST, 2_000).is_err());
    assert!(build_grant_request("project-1", "bad/id", DIGEST, 2_000).is_err());
    assert!(build_grant_request("project-1", "profile-1", &"A".repeat(64), 2_000).is_err());
    assert!(build_grant_request("project-1", "profile-1", DIGEST, 0).is_err());
    assert!(
        build_grant_request("project-1", "profile-1", DIGEST, MAX_SAFE_JSON_INTEGER + 1,).is_err()
    );
}

#[test]
fn grant_receipt_accepts_only_status_bound_fresh_and_replay_results() {
    let fresh =
        validate_grant_response(StatusCode::CREATED, &grant_response(false), &request()).unwrap();
    assert_eq!(
        fresh,
        ValidatedGrantExecutionConsent {
            grant_id: "project-consent-1".into(),
            replayed: false,
        }
    );
    let replay =
        validate_grant_response(StatusCode::OK, &grant_response(true), &request()).unwrap();
    assert_eq!(
        replay,
        ValidatedGrantExecutionConsent {
            grant_id: "project-consent-1".into(),
            replayed: true,
        }
    );
    assert!(validate_grant_response(StatusCode::OK, &grant_response(false), &request()).is_err());
    assert!(
        validate_grant_response(StatusCode::CREATED, &grant_response(true), &request()).is_err()
    );
}

#[test]
fn grant_receipt_rejects_shape_binding_and_time_drift() {
    for path in ["unknown", "project", "profile", "digest", "expiry", "time"] {
        let mut value = grant_response(false);
        match path {
            "unknown" => value["grant"]["extra"] = json!(true),
            "project" => value["grant"]["project_id"] = json!("project-2"),
            "profile" => value["grant"]["profile_id"] = json!("profile-2"),
            "digest" => value["grant"]["profile_sha256"] = json!("b".repeat(64)),
            "expiry" => value["grant"]["expires_at_ms"] = json!(2_001),
            "time" => value["grant"]["granted_at_ms"] = json!(2_000),
            _ => unreachable!(),
        }
        assert!(
            validate_grant_response(StatusCode::CREATED, &value, &request()).is_err(),
            "accepted {path} drift"
        );
    }
}

#[test]
fn grant_receipt_rejects_unknown_top_level_and_invalid_ids() {
    let mut unknown = grant_response(false);
    unknown["extra"] = json!(true);
    assert!(validate_grant_response(StatusCode::CREATED, &unknown, &request()).is_err());
    let mut missing = grant_response(false);
    missing.as_object_mut().unwrap().remove("replayed");
    assert!(validate_grant_response(StatusCode::CREATED, &missing, &request()).is_err());
    let mut wrong_type = grant_response(false);
    wrong_type["replayed"] = json!("false");
    assert!(validate_grant_response(StatusCode::CREATED, &wrong_type, &request()).is_err());
    let mut invalid = grant_response(false);
    invalid["grant"]["grant_id"] = json!("bad/id");
    assert!(validate_grant_response(StatusCode::CREATED, &invalid, &request()).is_err());
}

#[test]
fn revoke_receipt_requires_ok_and_exact_grant_binding() {
    let fresh =
        validate_revoke_response(StatusCode::OK, &revoke_response(false), "project-consent-1")
            .unwrap();
    assert_eq!(
        fresh,
        ValidatedRevokeExecutionConsent {
            event_id: "project-consent-event-2".into(),
            grant_id: "project-consent-1".into(),
            replayed: false,
        }
    );
    let replay =
        validate_revoke_response(StatusCode::OK, &revoke_response(true), "project-consent-1")
            .unwrap();
    assert_eq!(
        replay,
        ValidatedRevokeExecutionConsent {
            event_id: "project-consent-event-2".into(),
            grant_id: "project-consent-1".into(),
            replayed: true,
        }
    );
    assert!(
        validate_revoke_response(
            StatusCode::CREATED,
            &revoke_response(false),
            "project-consent-1"
        )
        .is_err()
    );
    assert!(
        validate_revoke_response(StatusCode::OK, &revoke_response(false), "project-consent-2")
            .is_err()
    );
}

#[test]
fn revoke_receipt_rejects_unknown_fields_and_invalid_times() {
    let mut unknown = revoke_response(false);
    unknown["revocation"]["extra"] = json!(true);
    assert!(validate_revoke_response(StatusCode::OK, &unknown, "project-consent-1").is_err());
    let mut unknown_top = revoke_response(false);
    unknown_top["extra"] = json!(true);
    assert!(validate_revoke_response(StatusCode::OK, &unknown_top, "project-consent-1").is_err());
    let mut invalid_time = revoke_response(false);
    invalid_time["revocation"]["revoked_at_ms"] = json!(0);
    assert!(validate_revoke_response(StatusCode::OK, &invalid_time, "project-consent-1").is_err());
}
