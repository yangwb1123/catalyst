#!/usr/bin/env python3
"""Exercise the opt-in Forge Web client-instance view candidates in Chromium."""

import json
import os
import sys
from urllib.parse import urlsplit

from playwright.sync_api import sync_playwright


SESSION_VIEW_PATH = "/api/v1/client-instances/session-view"
RESOURCE_VIEW_PATH = "/api/v1/client-instances/resource-view"
VIEWPORT = {"width": 1440, "height": 1400}
EFFECT_PATHS = (
    "/api/v1/devices",
    "/api/v1/device-placement",
    "/api/v1/runners",
    "/api/v1/dispatch",
)


def main(input_path: str) -> None:
    test_input = _load_input(input_path)
    page_url = test_input["page_url"]
    access_token = test_input["access_token"]
    expected_owner = test_input["owner"]
    expected_session_view = test_input["session_view"]
    expected_resource_view = test_input["resource_view"]
    page_errors: list[str] = []
    api_responses: list[str] = []

    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(**_launch_options())
        try:
            context = browser.new_context(viewport=VIEWPORT)
            _seed_session_token(context, access_token)
            page = context.new_page()
            _record_events(page, page_errors, api_responses)
            _open_console(page, page_url)
            _enable_accessibility_tree(page)

            actual_session_view = _assert_candidate_projection(
                page,
                access_token,
                SESSION_VIEW_PATH,
                "session-view",
                expected_session_view,
            )
            _assert_session_view_display_only(actual_session_view, expected_owner)

            actual_resource_view = _assert_candidate_projection(
                page,
                access_token,
                RESOURCE_VIEW_PATH,
                "resource-view",
                expected_resource_view,
            )
            _assert_resource_view_display_only(actual_resource_view, expected_owner)

            _assert_candidate_request_counts(api_responses)
            _assert_no_effect_route_contact(api_responses)
            _assert_browser_session(page, access_token, page_errors)
        finally:
            browser.close()


def _load_input(input_path: str) -> dict:
    with open(input_path, "r", encoding="utf-8") as input_file:
        return json.load(input_file)


def _launch_options() -> dict:
    launch_options = {
        "headless": True,
        "args": ["--force-renderer-accessibility"],
    }
    executable_path = os.environ.get("FORGE_BROWSER_EXECUTABLE")
    if executable_path:
        launch_options["executable_path"] = executable_path
    return launch_options


def _seed_session_token(context, access_token: str) -> None:
    token_key = json.dumps("sso_access_token:forge-console")
    token_value = json.dumps(access_token)
    context.add_init_script(
        f"window.sessionStorage.setItem({token_key}, {token_value});"
    )


def _record_events(page, page_errors: list[str], api_responses: list[str]) -> None:
    page.on("pageerror", lambda error: page_errors.append(str(error)))
    page.on(
        "response",
        lambda response: api_responses.append(
            f"{response.request.method} {urlsplit(response.url).path} {response.status}"
        )
        if urlsplit(response.url).path.startswith("/api/v1/")
        else None,
    )


def _open_console(page, page_url: str) -> None:
    response = page.goto(page_url, wait_until="domcontentloaded", timeout=90_000)
    if response is None or response.status != 200:
        raise AssertionError(
            "Forge Web client-instance route response was "
            f"{None if response is None else response.status}"
        )


def _enable_accessibility_tree(page) -> None:
    accessibility_button = page.locator("flt-semantics-placeholder")
    accessibility_button.wait_for(state="attached", timeout=30_000)
    accessibility_button.evaluate("element => element.click()")
    page.wait_for_timeout(500)


def _assert_candidate_projection(page, access_token, path, label, expected) -> dict:
    actual_view = _fetch_candidate(page, access_token, path)
    if actual_view != expected:
        raise AssertionError(
            f"Forge Web client-instance/{label} drifted from the canonical "
            f"projection: expected {expected!r}, got {actual_view!r}"
        )
    return actual_view


def _assert_candidate_request_counts(api_responses: list[str]) -> None:
    for path in (SESSION_VIEW_PATH, RESOURCE_VIEW_PATH):
        candidate_responses = [
            item for item in api_responses if item.endswith(f"{path} 200")
        ]
        if len(candidate_responses) != 1:
            raise AssertionError(
                "Forge Web client-instance candidate request count drifted: "
                f"path={path!r} responses={api_responses!r}"
            )


def _assert_no_effect_route_contact(api_responses: list[str]) -> None:
    effect_responses = [
        item for item in api_responses if any(path in item for path in EFFECT_PATHS)
    ]
    if effect_responses:
        raise AssertionError(
            "Forge Web client-instance journey contacted an execution/device route: "
            f"{effect_responses!r}"
        )


def _assert_browser_session(page, access_token: str, page_errors: list[str]) -> None:
    stored_token = page.evaluate(
        "window.sessionStorage.getItem('sso_access_token:forge-console')"
    )
    if stored_token != access_token:
        raise AssertionError(
            "Forge token was not retained in browser tab sessionStorage"
        )
    if page_errors:
        raise AssertionError(
            f"Forge Web client-instance page errors: {page_errors!r}"
        )


def _fetch_candidate(page, access_token: str, path: str) -> dict:
    with page.expect_response(
        lambda candidate: candidate.request.method == "GET"
        and urlsplit(candidate.url).path == path,
        timeout=90_000,
    ) as candidate_response:
        actual_response = page.evaluate(
            """
            async ({accessToken, path}) => {
              const response = await fetch(path, {
                method: "GET",
                headers: {Authorization: `Bearer ${accessToken}`},
                cache: "no-store",
              });
              return {status: response.status, body: await response.text()};
            }
            """,
            {"accessToken": access_token, "path": path},
        )

    if actual_response.get("status") != 200:
        raise AssertionError(
            f"Forge Web client-instance candidate {path} returned "
            f"{actual_response.get('status')}: {actual_response.get('body')!r}"
        )
    if candidate_response.value.status != 200:
        raise AssertionError(
            f"Forge Web client-instance candidate response event disagreed for {path}: "
            f"{candidate_response.value.status}"
        )
    try:
        return json.loads(actual_response["body"])
    except (KeyError, TypeError, json.JSONDecodeError) as error:
        raise AssertionError(
            f"Forge Web client-instance candidate {path} was not valid JSON: "
            f"{actual_response!r}"
        ) from error


def _assert_session_view_display_only(view: dict, owner: dict) -> None:
    expected_keys = {
        "schema_version",
        "evaluation_mode",
        "owner_declaration",
        "owner_declaration_unverified",
        "instances",
        "read_only",
        "authority",
    }
    if not isinstance(view, dict) or set(view) != expected_keys:
        raise AssertionError(f"Forge Web session view had an open shape: {view!r}")
    if (
        view["schema_version"] != "forge.client-instance-session-view/v1"
        or view["evaluation_mode"] != "owner_bound_session_view_only"
        or view["owner_declaration"] != owner
        or view["owner_declaration_unverified"] is not True
        or view["read_only"] is not True
        or not isinstance(view["instances"], list)
        or not isinstance(view["authority"], dict)
        or any(view["authority"].values())
    ):
        raise AssertionError(f"Forge Web session view crossed its display boundary: {view!r}")


def _assert_resource_view_display_only(view: dict, owner: dict) -> None:
    expected_keys = {
        "schema_version",
        "evaluation_mode",
        "owner_declaration",
        "owner_declaration_unverified",
        "instances",
        "devices",
        "device_attributes_unverified",
        "read_only",
        "authority",
    }
    if not isinstance(view, dict) or set(view) != expected_keys:
        raise AssertionError(f"Forge Web resource view had an open shape: {view!r}")
    if (
        view["schema_version"] != "forge.client-instance-resource-view/v1"
        or view["evaluation_mode"] != "owner_bound_instance_resource_view_only"
        or view["owner_declaration"] != owner
        or view["owner_declaration_unverified"] is not True
        or view["device_attributes_unverified"] is not True
        or view["read_only"] is not True
        or not isinstance(view["instances"], list)
        or not isinstance(view["devices"], list)
        or not isinstance(view["authority"], dict)
        or any(view["authority"].values())
    ):
        raise AssertionError(f"Forge Web resource view crossed its display boundary: {view!r}")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit(f"usage: {sys.argv[0]} INPUT_JSON")
    main(sys.argv[1])
