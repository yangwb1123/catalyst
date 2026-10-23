#!/usr/bin/env python3
"""Exercise the Forge Console's real Flutter Web route in Chromium."""

import json
import os
import sys
from urllib.parse import parse_qs, urlsplit

from playwright.sync_api import TimeoutError as PlaywrightTimeoutError
from playwright.sync_api import sync_playwright

from forge_console_browser_e2e_helpers import (
    post_session_device_observation,
    post_session_runner_receipt_observation,
)
from forge_console_browser_e2e_assertions import (
    _assert_change_feed_cursor_resumes_after_reload,
    _assert_deep_link_path,
    _assert_run_attempt_lease_dispatch_preflight_display_only,
    _assert_run_observed_display_only,
    _change_feed_cursor,
    _wait_for_accessible_text,
    _wait_for_visible_text,
)


def main(input_path: str) -> None:
    with open(input_path, "r", encoding="utf-8") as input_file:
        test_input = json.load(input_file)

    page_url = test_input["page_url"]
    access_token = test_input["access_token"]
    conversation_id = test_input["conversation_id"]
    prompt = test_input["prompt"]
    conversation_title = test_input.get("conversation_title", "Shared from client A")
    run_id = test_input.get("run_id")
    preflight_request = test_input.get("run_attempt_lease_dispatch_preflight_request")
    preflight_expected = test_input.get("run_attempt_lease_dispatch_preflight_expected")
    reload_session = bool(test_input.get("reload_session", False))
    deep_link = bool(test_input.get("deep_link", False))
    prompt_path = f"/api/v1/conversations/{conversation_id}/prompts"
    page_errors: list[str] = []
    api_responses: list[str] = []

    with sync_playwright() as playwright:
        browser = _launch_browser(playwright)
        try:
            page = _new_browser_page(browser, access_token)
            _record_page_events(page, page_errors, api_responses)
            _open_conversation(
                page, page_url, conversation_id, conversation_title,
                reload_session, deep_link, run_id, access_token,
            )
            if run_id:
                _exercise_run(page, test_input, access_token, conversation_id, run_id, conversation_title)
            elif preflight_request is None:
                _append_prompt(page, prompt, prompt_path)
            if preflight_request is not None:
                _assert_preflight(
                    page, access_token, conversation_id, preflight_request, preflight_expected
                )
            if page_errors:
                raise AssertionError("Forge Web raised browser errors: " + "; ".join(page_errors))
        except PlaywrightTimeoutError as error:
            _raise_interaction_timeout(page, api_responses, page_errors, error)
        finally:
            browser.close()


def _launch_browser(playwright):
    launch_options = {
        "headless": True,
        "args": ["--force-renderer-accessibility"],
    }
    executable_path = os.environ.get("FORGE_BROWSER_EXECUTABLE")
    if executable_path:
        launch_options["executable_path"] = executable_path
    return playwright.chromium.launch(**launch_options)


def _new_browser_page(browser, access_token):
    context = browser.new_context(viewport={"width": 1440, "height": 1400})
    token_key = json.dumps("sso_access_token:forge-console")
    token_value = json.dumps(access_token)
    context.add_init_script(
        f"window.sessionStorage.setItem({token_key}, {token_value});"
    )
    return context.new_page()


def _record_page_events(page, page_errors, api_responses) -> None:
    page.on("pageerror", lambda error: page_errors.append(str(error)))
    page.on(
        "response",
        lambda response: api_responses.append(
            f"{response.request.method} {urlsplit(response.url).path} {response.status}"
        )
        if urlsplit(response.url).path.startswith("/api/v1/")
        else None,
    )


def _open_conversation(
    page, page_url, conversation_id, conversation_title,
    reload_session, deep_link, run_id, access_token,
) -> None:
    response = page.goto(page_url, wait_until="domcontentloaded", timeout=90_000)
    if response is None or response.status != 200:
        raise AssertionError(
            f"Forge Web route response was {None if response is None else response.status}"
        )
    if deep_link:
        _assert_deep_link_path(page, conversation_id)
    _enable_accessibility(page, reload_session, run_id)
    if deep_link:
        _wait_for_accessible_text(page, "Prompt history")
    else:
        page.get_by_text(conversation_title, exact=False).first.click(timeout=30_000)
    _wait_for_accessible_text(page, "Prompt history")

    stored_token = page.evaluate(
        "window.sessionStorage.getItem('sso_access_token:forge-console')"
    )
    if stored_token != access_token:
        raise AssertionError("Forge token was not retained in browser tab sessionStorage")
    if reload_session and not run_id:
        _assert_change_feed_cursor_resumes_after_reload(
            page, conversation_title, conversation_id, deep_link
        )


def _enable_accessibility(page, reload_session, run_id) -> None:
    accessibility_button = page.locator("flt-semantics-placeholder")
    accessibility_button.wait_for(state="attached", timeout=30_000)
    if reload_session and not run_id:
        # Flutter Web starts the authenticated route after its semantics bridge
        # is enabled. Capture the first feed around that click to prove bootstrap.
        with page.expect_response(
            _is_change_feed_response,
            timeout=90_000,
        ) as initial_change_response:
            accessibility_button.evaluate("element => element.click()")
        initial_after_cursor = _change_feed_cursor(initial_change_response.value)
        if initial_after_cursor != 0:
            raise AssertionError(
                "Forge Web change-feed bootstrap did not start at cursor 0: "
                f"{initial_after_cursor}"
            )
    else:
        accessibility_button.evaluate("element => element.click()")


def _exercise_run(
    page, test_input, access_token, conversation_id, run_id, title
) -> None:
    _wait_for_accessible_text(page, run_id)
    run_observed = test_input.get("run_observed")
    if run_observed is not None:
        _assert_run_observation(page, access_token, conversation_id, run_id, run_observed)
    page.get_by_text(run_id, exact=False).first.click(timeout=30_000)
    _wait_for_accessible_text(page, f"Run timeline · {run_id}")
    _wait_for_visible_text(page, "run_started")
    _wait_for_visible_text(page, "run_finished")
    _assert_timeline_cursor_resumes(page, title, run_id)
    session_observation = test_input.get("session_observation")
    if session_observation is not None:
        _import_device_observation(
            page, access_token, conversation_id, run_id, session_observation
        )
    runner_execution_observation = test_input.get("runner_execution_observation")
    if runner_execution_observation is not None:
        _import_runner_execution_observation(page, runner_execution_observation)
    session_runner_receipt_observation = test_input.get("session_runner_receipt_observation")
    if session_runner_receipt_observation is not None:
        _import_runner_receipt_observation(
            page, access_token, conversation_id, run_id, session_runner_receipt_observation
        )
    body_text = page.locator("body").inner_text(timeout=5_000)
    if "deterministic Run observation fixture" in body_text or "private event payload" in body_text:
        raise AssertionError("Forge Web Run timeline exposed payload text")


def _assert_run_observation(page, access_token, conversation_id, run_id, expected) -> None:
    # The ordinary Forge entry point intentionally leaves the candidate reader
    # unset. Exercise the opt-in transport without changing the production Gate.
    response = page.evaluate(
        """
        async ({conversationID, runID, accessToken}) => {
          const path = `/api/v1/conversations/${encodeURIComponent(conversationID)}/runs/${encodeURIComponent(runID)}/observation`;
          const response = await fetch(path, {
            method: "GET",
            headers: {Authorization: `Bearer ${accessToken}`},
            cache: "no-store",
          });
          return {status: response.status, body: await response.text()};
        }
        """,
        {
            "conversationID": conversation_id,
            "runID": run_id,
            "accessToken": access_token,
        },
    )
    actual = _assert_projection_response(response, expected, "Forge Web Run observation")
    _assert_run_observed_display_only(actual, conversation_id, run_id)


def _assert_timeline_cursor_resumes(page, title, run_id) -> None:
    # Reload with the same tab credential and owner-bound Run checkpoint. The
    # fresh route must not replay the first page's markers.
    page.reload(wait_until="domcontentloaded", timeout=90_000)
    accessibility_button = page.locator("flt-semantics-placeholder")
    accessibility_button.wait_for(state="attached", timeout=30_000)
    accessibility_button.evaluate("element => element.click()")
    page.get_by_text(title, exact=False).first.click(timeout=30_000)
    _wait_for_accessible_text(page, "Prompt history")
    _wait_for_accessible_text(page, run_id)
    page.get_by_label(run_id, exact=False).first.click(timeout=30_000)
    _wait_for_accessible_text(page, f"Run timeline · {run_id}")
    _wait_for_accessible_text(page, "No timeline markers to show.")
    if page.get_by_text("run_started", exact=False).count() or page.get_by_text(
        "run_finished", exact=False
    ).count():
        raise AssertionError("Forge Web remount replayed Run timeline markers")


def _open_observation_dialog(page, button_name, textbox_name):
    page.get_by_role("button", name=button_name, exact=True).click(timeout=30_000)
    textbox = page.get_by_role("textbox", name=textbox_name, exact=True)
    textbox.wait_for(state="visible", timeout=30_000)
    return textbox


def _submit_observation(page, textbox, observation) -> None:
    textbox.fill(json.dumps(observation, separators=(",", ":")))
    page.get_by_role("button", name="Import", exact=True).last.click(timeout=30_000)


def _import_device_observation(page, access_token, conversation_id, run_id, request) -> None:
    observation = post_session_device_observation(
        page, access_token, conversation_id, run_id, request
    )
    textbox = _open_observation_dialog(
        page, "Import offline device observation", "Canonical observation JSON"
    )
    mutated = json.loads(json.dumps(observation, separators=(",", ":")))
    mutated["selected_device_id"] = "candidate-a"
    _submit_observation(page, textbox, mutated)
    _wait_for_visible_text(page, "Invalid offline device observation.")
    page.get_by_role("button", name="Cancel", exact=True).click(timeout=30_000)
    textbox = _open_observation_dialog(
        page, "Import offline device observation", "Canonical observation JSON"
    )
    _submit_observation(page, textbox, observation)
    _wait_for_visible_text(page, "Devices: 9 · Runner instances: 9")
    _wait_for_visible_text(page, "Eligible declared devices: 2 · instances: 2")
    # Resolve the first lazy row before scrolling; a fixed large wheel delta can
    # virtualize the first rows away on different browser viewport sizes.
    _wait_for_visible_text(page, "Device: candidate-a")
    page.mouse.wheel(0, 5000)
    page.wait_for_timeout(500)
    for _ in range(12):
        if page.get_by_text("Device: candidate-i", exact=False).count():
            break
        page.mouse.wheel(0, 1200)
        page.wait_for_timeout(250)
    _wait_for_visible_text(page, "Device: candidate-i")


def _import_runner_execution_observation(page, observation) -> None:
    page.mouse.wheel(0, -5000)
    page.wait_for_timeout(500)
    textbox = _open_observation_dialog(
        page, "Import Runner execution observation",
        "Canonical Runner execution observation JSON",
    )
    _submit_observation(page, textbox, observation)
    page.mouse.wheel(0, 5000)
    page.wait_for_timeout(500)
    _wait_for_visible_text(page, "Runner execution intent preview")
    _wait_for_visible_text(page, "attempt-1")
    _wait_for_visible_text(page, "command-1")
    _wait_for_visible_text(page, "runner-1")


def _import_runner_receipt_observation(
    page, access_token, conversation_id, run_id, observation
) -> None:
    page.mouse.wheel(0, -5000)
    page.wait_for_timeout(500)
    post_session_runner_receipt_observation(
        page, access_token, conversation_id, run_id, observation
    )
    textbox = _open_observation_dialog(
        page, "Import session Runner receipt observation",
        "Canonical session Runner receipt observation JSON",
    )
    # Prove that the local import rejects a caller mutation before displaying
    # the canonical value; still require exactly one authenticated preview POST.
    mutated = json.loads(json.dumps(observation, separators=(",", ":")))
    mutated["selected_target_id"] = "runner-1"
    _submit_observation(page, textbox, mutated)
    _wait_for_visible_text(page, "Invalid or foreign session Runner receipt observation.")
    # Reopen so the rejected value cannot be reused by a successful import.
    page.get_by_role("button", name="Cancel", exact=True).click(timeout=30_000)
    textbox = _open_observation_dialog(
        page, "Import session Runner receipt observation",
        "Canonical session Runner receipt observation JSON",
    )
    _submit_observation(page, textbox, observation)
    _assert_runner_receipt_preview(page, observation)


def _assert_runner_receipt_preview(page, observation) -> None:
    # The card follows bounded inventory cards in a lazy ListView. Materialize
    # it in finite increments rather than assuming one wheel delta suffices.
    for _ in range(24):
        if page.get_by_text("Session Runner receipt preview", exact=False).count():
            break
        page.mouse.wheel(0, 1200)
        page.wait_for_timeout(150)
    _wait_for_visible_text(page, "Session Runner receipt preview")
    _wait_for_visible_text(page, "attempt-1")
    _wait_for_visible_text(page, "command-1")
    _wait_for_visible_text(page, "runner-1")
    receipt = observation.get("receipt_observation", {})
    _wait_for_visible_text(page, receipt.get("disposition_kind", ""))
    _wait_for_visible_text(page, receipt.get("follow_up", ""))


def _append_prompt(page, prompt, prompt_path) -> None:
    prompt_field = page.get_by_role("textbox", name="Enter a prompt to send.", exact=True)
    if not prompt_field.count():
        prompt_field = page.get_by_role("textbox").last
    # Focus Flutter's hidden platform input so editing enables Append prompt.
    prompt_field.click(timeout=30_000)
    page.keyboard.press("Control+A")
    page.keyboard.insert_text(prompt)
    with page.expect_response(
        lambda response: response.request.method == "POST"
        and urlsplit(response.url).path == prompt_path,
        timeout=30_000,
    ) as prompt_post:
        page.get_by_role("button", name="Append prompt", exact=True).click()
    post_response = prompt_post.value
    if post_response.status != 201:
        raise AssertionError(f"Forge Prompt submission returned {post_response.status}")
    page.wait_for_timeout(250)


def _assert_preflight(page, access_token, conversation_id, request, expected) -> None:
    if not isinstance(request, dict) or not isinstance(expected, dict):
        raise AssertionError("Forge Web Run-Attempt lease preflight input must be objects")
    run_id = request.get("run_id")
    if not isinstance(run_id, str) or not run_id:
        raise AssertionError(
            "Forge Web Run-Attempt lease preflight request must include run_id"
        )
    response = page.evaluate(
        """
        async ({conversationID, runID, accessToken, request}) => {
          const path = `/api/v1/conversations/${encodeURIComponent(conversationID)}/runs/${encodeURIComponent(runID)}/attempt-lease-dispatch-preflight/preview`;
          const response = await fetch(path, {
            method: "POST",
            headers: {
              Authorization: `Bearer ${accessToken}`,
              "Content-Type": "application/json",
            },
            body: JSON.stringify(request),
            cache: "no-store",
          });
          return {status: response.status, body: await response.text()};
        }
        """,
        {
            "conversationID": conversation_id,
            "runID": run_id,
            "accessToken": access_token,
            "request": request,
        },
    )
    actual = _assert_projection_response(
        response, expected, "Forge Web Run-Attempt lease preflight"
    )
    _assert_run_attempt_lease_dispatch_preflight_display_only(actual, conversation_id, run_id)


def _assert_projection_response(response, expected, label):
    if response.get("status") != 200:
        raise AssertionError(
            f"{label} returned {response.get('status')}: {response.get('body')!r}"
        )
    try:
        actual = json.loads(response["body"])
    except (KeyError, TypeError, json.JSONDecodeError) as error:
        raise AssertionError(f"{label} was not valid JSON: {response!r}") from error
    if actual != expected:
        raise AssertionError(
            f"{label} drifted from the canonical projection: expected {expected!r}, got {actual!r}"
        )
    return actual


def _raise_interaction_timeout(page, api_responses, page_errors, error) -> None:
    body_text = page.locator("body").inner_text(timeout=5_000)
    accessible_labels = page.locator("flt-semantics[aria-label]").evaluate_all(
        "nodes => nodes.map(node => node.getAttribute('aria-label')).slice(0, 80)"
    )
    raise AssertionError(
        "Timed out during Forge Web interaction; "
        f"visible page text={body_text!r}; "
        f"accessible labels={accessible_labels!r}; API responses={api_responses!r}"
        f"; page errors={page_errors!r}"
    ) from error


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: forge_console_browser_e2e.py <private-input.json>")
    main(sys.argv[1])
