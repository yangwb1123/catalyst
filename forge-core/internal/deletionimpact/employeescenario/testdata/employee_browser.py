"""Run one branch of the isolated employee UI against its real loopback server."""

import hashlib
import json
import os
import re
import sys
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright


PAGE = "/fixture/employee"
SCRIPT = "/fixture/employee.js"
LIST = "/employees"
ACTION = "/employees?id=1"
WIRE = "forgeos.test.synthetic-employee-browser-observation/v1"
TIMEOUT_MS = 6000


class FixtureAssertion(Exception):
    """Only fixed, non-secret failure reasons belong on the process output."""


def require(condition, reason):
    if not condition:
        raise FixtureAssertion(reason)


def load_inputs():
    raw = sys.stdin.buffer.read(8193)
    require(len(raw) <= 8192, "browser input exceeds its bound")
    value = json.loads(raw)
    require(isinstance(value, dict) and set(value) == {
        "base_url", "branch", "chrome_path", "token"
    } and all(isinstance(field, str) for field in value.values()),
        "browser input does not match its closed shape")
    parsed = urlsplit(value["base_url"])
    require(parsed.port and value["base_url"] == f"http://127.0.0.1:{parsed.port}",
            "browser origin must be a literal IPv4 loopback endpoint")
    require(value["branch"] in ("denied", "allowed"), "unknown browser branch")
    require(os.path.isabs(value["chrome_path"]), "browser executable must be absolute")
    require(re.fullmatch(r"[A-Za-z0-9._-]{1,4096}", value["token"]),
            "unexpected fixture token shape")
    return value


def attach_loopback_routes(context, origin, token):
    counts = {"GET": 0, "DELETE": 0}
    public = {("GET", origin + PAGE), ("GET", origin + SCRIPT)}
    protected = {("GET", origin + LIST), ("DELETE", origin + ACTION)}

    def route_request(route):
        request = route.request
        key = (request.method, request.url)
        if key in public:
            route.continue_()
        elif key in protected:
            counts[request.method] += 1
            headers = dict(request.headers)
            headers["authorization"] = "Bearer " + token
            route.continue_(headers=headers)
        else:
            route.abort()

    context.route("**/*", route_request)
    return counts


def show_employee_page(page, origin):
    with page.expect_response(lambda r: r.request.method == "GET" and r.url == origin + SCRIPT) as js:
        with page.expect_response(lambda r: r.request.method == "GET" and r.url == origin + LIST) as initial:
            html = page.goto(origin + PAGE, wait_until="domcontentloaded")
    require(html is not None and html.status == 200 and js.value.status == 200
            and initial.value.status == 200, "fixture UI or initial API read did not load")
    return hashlib.sha256(html.body()).hexdigest(), hashlib.sha256(js.value.body()).hexdigest()


def employee_ids(page, want):
    rows = page.get_by_role("list", name="Employee list", exact=True).get_by_role("listitem")
    expect(rows).to_have_count(len(want), timeout=TIMEOUT_MS)
    actual = [int(row.get_attribute("data-employee-id")) for row in rows.all()]
    require(actual == want, "visible employee IDs differ from the expected fixture branch")
    for row, identifier in zip(rows.all(), actual):
        expect(row.get_by_text(f"Employee {identifier}", exact=True)).to_be_visible(timeout=TIMEOUT_MS)
    return actual


def run_branch(page, origin, branch, counts):
    html_sha, script_sha = show_employee_page(page, origin)
    employee_ids(page, [1, 2])
    dialog = page.get_by_role("dialog", name="Confirm employee removal", exact=True)
    remove = page.get_by_role("button", name="Remove employee 1", exact=True)
    remove.click()
    expect(dialog).to_be_visible(timeout=TIMEOUT_MS)
    require(counts == {"GET": 1, "DELETE": 0}, "opening confirmation issued a request")
    dialog.get_by_role("button", name="Cancel", exact=True).click()
    expect(dialog).to_be_hidden(timeout=TIMEOUT_MS)
    cancelled = counts["DELETE"]
    require(cancelled == 0 and counts["GET"] == 1, "cancellation issued an API request")
    employee_ids(page, [1, 2])
    remove.click()
    expect(dialog).to_be_visible(timeout=TIMEOUT_MS)
    with page.expect_response(lambda r: r.request.method == "DELETE" and r.url == origin + ACTION) as deletion:
        dialog.get_by_role("button", name="Confirm", exact=True).click()
    status = deletion.value.status
    allowed = branch == "allowed"
    require(status == (204 if allowed else 403), "real fixture DELETE returned an unexpected status")
    expect(page.get_by_role("alert")).to_have_text(
        "Employee list updated" if allowed else "Request denied", timeout=TIMEOUT_MS)
    visible = employee_ids(page, [2] if allowed else [1, 2])
    require(counts == {"GET": 2 if allowed else 1, "DELETE": 1}, "unexpected API request counts")
    return {"api_version": WIRE, "branch": branch, "cancel_delete_requests": cancelled,
            "confirmed_delete_requests": counts["DELETE"], "delete_status": status,
            "get_requests": counts["GET"], "html_sha256": html_sha, "script_sha256": script_sha,
            "visible_employee_ids": visible}


def launch_fixture(value):
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(
            executable_path=value["chrome_path"], chromium_sandbox=True, timeout=TIMEOUT_MS,
            args=["--disable-background-networking", "--disable-component-update"],
        )
        try:
            context = browser.new_context(service_workers="block", accept_downloads=False)
            try:
                counts = attach_loopback_routes(context, value["base_url"], value["token"])
                page = context.new_page()
                page.set_default_timeout(TIMEOUT_MS)
                trace = run_branch(page, value["base_url"], value["branch"], counts)
                trace["browser_version"] = browser.version
                return trace
            finally:
                context.close()
        finally:
            browser.close()


def main():
    try:
        trace = launch_fixture(load_inputs())
        print(json.dumps(trace, ensure_ascii=True, sort_keys=True, separators=(",", ":")))
        return 0
    except FixtureAssertion as exc:
        print(str(exc), file=sys.stderr)
    except Exception:
        # Playwright errors can include request metadata; do not echo them.
        print("synthetic browser fixture failed before its bounded observation", file=sys.stderr)
    return 1


if __name__ == "__main__":
    sys.exit(main())
