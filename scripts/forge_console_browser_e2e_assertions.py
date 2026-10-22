#!/usr/bin/env python3
"""Assertions and page-plumbing helpers for the Forge Console browser E2E."""

from urllib.parse import parse_qs, urlsplit

from playwright.sync_api import TimeoutError as PlaywrightTimeoutError


def _wait_for_accessible_text(page, expected_text: str) -> None:
    page.wait_for_function(
        "expected => Array.from(document.querySelectorAll('flt-semantics[aria-label]'))"
        ".some(node => (node.getAttribute('aria-label') || '').includes(expected))",
        arg=expected_text,
        timeout=30_000,
    )


def _wait_for_visible_text(page, expected_text: str) -> None:
    deadline_ms = 30_000
    elapsed_ms = 0
    while elapsed_ms < deadline_ms:
        locator = page.get_by_text(expected_text, exact=False).first
        if locator.count():
            try:
                locator.scroll_into_view_if_needed(timeout=1_000)
                if locator.is_visible():
                    return
            except PlaywrightTimeoutError:
                pass
            except Exception:
                # Flutter Web may replace a semantics node while a dialog
                # closes or a lazy list materializes; reacquire it next pass.
                pass
        try:
            if expected_text in page.locator("body").inner_text(timeout=1_000):
                return
        except Exception:
            pass
        page.mouse.wheel(0, 1_000)
        page.wait_for_timeout(250)
        elapsed_ms += 250
    page.get_by_text(expected_text, exact=False).first.wait_for(
        state="visible", timeout=1_000
    )


def _assert_run_observed_display_only(
    observation: dict, conversation_id: str, run_id: str
) -> None:
    """Keep the browser candidate bound and content-free."""
    expected_keys = {
        "api_version",
        "owner_ref",
        "conversation_id",
        "run_id",
        "prompt_id",
        "created_at_ms",
        "latest_sequence",
        "status",
        "metadata_observed",
        "content_included",
        "authority",
    }
    if not isinstance(observation, dict) or set(observation) != expected_keys:
        raise AssertionError(
            f"Forge Web Run observation had an open or incomplete shape: {observation!r}"
        )
    if (
        observation["api_version"] != "forge.run.observed.v1"
        or observation["conversation_id"] != conversation_id
        or observation["run_id"] != run_id
        or not observation["owner_ref"]
        or observation["metadata_observed"] is not True
        or observation["content_included"] is not False
    ):
        raise AssertionError(
            f"Forge Web Run observation lost its binding/display boundary: {observation!r}"
        )
    authority = observation["authority"]
    expected_authority_keys = {
        "identity_verified",
        "owner_authorized",
        "run_authoritative",
        "persistence_attested",
        "content_provenance_verified",
        "reservation_created",
        "execution_authorized",
        "dispatch_performed",
    }
    if (
        not isinstance(authority, dict)
        or set(authority) != expected_authority_keys
        or any(value is not False for value in authority.values())
    ):
        raise AssertionError(
            f"Forge Web Run observation exposed authority: {observation!r}"
        )


def _assert_run_attempt_lease_dispatch_preflight_display_only(
    observation: dict, conversation_id: str, run_id: str
) -> None:
    """Keep the browser preflight candidate metadata-only and path-bound."""
    expected_keys = {
        "schema_version",
        "evaluation_mode",
        "owner",
        "conversation_id",
        "run_id",
        "run_status",
        "run_state_admissible",
        "attempt_id",
        "attempt_state",
        "attempt_state_admissible",
        "command_id",
        "intent_target_id",
        "lease_epoch",
        "lease_active",
        "evaluated_at_ms",
        "candidate_count",
        "declarative_ready_count",
        "declarative_preflight_ready",
        "rejection_reasons",
        "selected_target_id",
        "preview_only",
        "authority",
    }
    if not isinstance(observation, dict) or set(observation) != expected_keys:
        raise AssertionError(
            "Forge Web Run-Attempt lease preflight had an open or incomplete shape: "
            f"{observation!r}"
        )
    if (
        observation["schema_version"]
        != "forge.run-attempt-lease-dispatch-preflight/v1"
        or observation["evaluation_mode"] != "pure_run_attempt_lease_dispatch_preflight"
        or observation["conversation_id"] != conversation_id
        or observation["run_id"] != run_id
        or observation["selected_target_id"] is not None
        or observation["declarative_preflight_ready"] is not True
        or observation["rejection_reasons"] != []
        or observation["preview_only"] is not True
    ):
        raise AssertionError(
            "Forge Web Run-Attempt lease preflight lost its binding/display boundary: "
            f"{observation!r}"
        )
    authority = observation["authority"]
    if not isinstance(authority, dict) or set(authority) != {
        "identity_verified",
        "run_authoritative",
        "attempt_persisted",
        "lease_issued",
        "reservation_created",
        "execution_authorized",
        "dispatch_performed",
        "audit_published",
    } or any(value is not False for value in authority.values()):
        raise AssertionError(
            f"Forge Web Run-Attempt lease preflight exposed authority: {observation!r}"
        )


def _assert_change_feed_cursor_resumes_after_reload(
    page, conversation_title: str, conversation_id: str, deep_link: bool
) -> None:
    """Prove the real Web route persists and resumes its owner change cursor."""
    page.wait_for_function(
        "prefix => Object.keys(window.localStorage).some(key => {"
        "  if (!key.startsWith(prefix)) return false;"
        "  try { return Number(JSON.parse(window.localStorage.getItem(key)).cursor) > 0; }"
        "  catch (_) { return false; }"
        "})",
        arg="forge_conversation_changes_v1:",
        timeout=30_000,
    )

    with page.expect_response(
        _is_change_feed_response,
        timeout=90_000,
    ) as resumed_change_response:
        page.reload(wait_until="domcontentloaded", timeout=90_000)
        accessibility_button = page.locator("flt-semantics-placeholder")
        accessibility_button.wait_for(state="attached", timeout=30_000)
        accessibility_button.evaluate("element => element.click()")
    resumed_after_cursor = _change_feed_cursor(resumed_change_response.value)
    if resumed_after_cursor <= 0:
        raise AssertionError(
            "Forge Web reload replayed the initial change cursor: "
            f"{resumed_after_cursor}"
        )
    if deep_link:
        _assert_deep_link_path(page, conversation_id)
    else:
        page.get_by_text(conversation_title, exact=False).first.click(timeout=30_000)
    _wait_for_accessible_text(page, "Prompt history")


def _assert_deep_link_path(page, conversation_id: str) -> None:
    expected_path = f"/forge/conversations/{conversation_id}"
    actual_path = urlsplit(page.url).path
    if actual_path != expected_path:
        raise AssertionError(
            f"Forge Web deep link changed unexpectedly: expected {expected_path!r}, got {actual_path!r}"
        )


def _is_change_feed_response(response) -> bool:
    return (
        response.request.method == "GET"
        and urlsplit(response.url).path == "/api/v1/conversation-changes"
    )


def _change_feed_cursor(response) -> int:
    """Return the exact cursor used by a change-feed GET response."""
    if response.status != 200:
        raise AssertionError(
            f"Forge Web change-feed request returned {response.status}"
        )
    query = parse_qs(urlsplit(response.url).query)
    values = query.get("after_cursor")
    if values is None or len(values) != 1:
        raise AssertionError(
            f"Forge Web change-feed request omitted after_cursor: {response.url}"
        )
    try:
        return int(values[0])
    except ValueError as error:
        raise AssertionError(
            f"Forge Web change-feed cursor was invalid: {response.url}"
        ) from error


