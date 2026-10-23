// Tests for harness/acceptance.mjs (node:test, zero external deps).
// Run: node --test harness/test_acceptance.mjs   (or: node --test harness/)
//
// Two layers, mirroring the gate's design:
//   1. integration — drive the real CLI against the real repo (ACCEPTED, exit 0).
//   2. unit — exercise the PURE `decide()` verdict over crafted result arrays,
//      including the honesty invariant that N/A is NOT counted as satisfied.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import {
  readFileSync, mkdirSync, mkdtempSync, writeFileSync, rmSync, existsSync,
} from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

import * as acc from './acceptance.mjs';
import { resolveCoverageThreshold, judgeCoverage, computeCoverageThreshold } from './adapters.mjs';
import { discoverProjectTestPlans } from './adapters/project.mjs';
import { parseRules } from './arch/scan.mjs';
import {
  categorize, withCategory, APPLICABLE, INAPPLICABLE, NO_TOOL, ROOT, run as runCommand,
} from './acceptance-kernel.mjs';
const {
  ACCEPTANCE_CRITERIA,
  decide,
  PASS,
  FAIL,
  NA,
  LOAD_BEARING,
  probeCoverage,
  probeNotApplicable,
  probeSCA,
  readProjectLifecycle,
  runCountedTest,
  runPythonSuites,
} = acc;
const noTool = () => ({ ok: false, code: 127, out: 'tool unavailable' });

// allPass builds a results array where every load-bearing criterion is PASS,
// then applies the given overrides — so a test can isolate ONE criterion's
// status without tripping the P10 "all six load-bearing must PASS" guard.
const allPass = (overrides = []) => {
  const changed = new Map(overrides.map((item) => [item.criterion, item.status]));
  return ACCEPTANCE_CRITERIA.map((criterion) => withCategory({
    criterion, status: changed.get(criterion) ?? PASS, detail: 'x',
  }));
};

const ACCEPT_PATH = join(dirname(fileURLToPath(import.meta.url)), 'acceptance.mjs');

// Helper: build a result row the way the gate's probes do.
const row = (criterion, status) => withCategory({ criterion, status, detail: 'x' });

// --- smoke: importing acceptance.mjs must have no side effects (main not run) -
test('importing acceptance.mjs produces no output and exits 0 (no side effects)', () => {
  const specifier = pathToFileURL(ACCEPT_PATH).href;
  const res = spawnSync(
    process.execPath,
    ['-e', `import(${JSON.stringify(specifier)})`],
    { encoding: 'utf8' },
  );
  assert.equal(res.status, 0, `exit 0 expected; stderr:\n${res.stderr}`);
  assert.equal(res.stdout, '', `import must print nothing; got:\n${res.stdout}`);
  assert.equal(typeof decide, 'function');
});

test('acceptance command boundary suppresses Python bytecode in all descendants', () => {
  const res = runCommand(process.execPath, ['-e',
    'console.log(process.env.PYTHONDONTWRITEBYTECODE)'], { PYTHONDONTWRITEBYTECODE: '' });
  assert.equal(res.ok, true);
  assert.equal(res.out, '1');
});

test('canonical governance probe emits no exact-package Python cache', () => {
  const caches = [
    'decision_' + 'capsule_contract', 'kernel_decision_contract',
    'kernel_operational_contract', 'legacy_governance_' + 'read_import_contract',
  ]
    .map((name) => join(ROOT, 'harness', name, '__pycache__'));
  assert.deepEqual(caches.filter(existsSync), []);
  assert.equal(acc.probeArch().status, PASS);
  assert.deepEqual(caches.filter(existsSync), []);
  assert.match(acc.probeArch.toString(), /run\('python3', \[join\(HARNESS_DIR, 'check\.py'\)\]\)/);
});

test('portable Skill Python is not misclassified as unowned application source', () => {
  const dir = mkdtempSync(join(tmpdir(), 'acceptance-skill-source-'));
  try {
    const skill = join(dir, 'skills', 'portable', 'scripts');
    mkdirSync(skill, { recursive: true });
    writeFileSync(join(skill, 'capture.py'), 'pass\n');
    // Repository tooling in scripts/ is not unowned application source either:
    // its suites are executed by the Python lane, not by project discovery.
    mkdirSync(join(dir, 'scripts'), { recursive: true });
    writeFileSync(join(dir, 'scripts', 'browser_e2e.py'), 'pass\n');
    let plans = discoverProjectTestPlans(dir);
    assert.equal(plans.some((plan) => plan.label === 'python:unowned-source'), false);

    writeFileSync(join(dir, 'orphan.py'), 'pass\n');
    plans = discoverProjectTestPlans(dir);
    assert.equal(plans.some((plan) => plan.label === 'python:unowned-source'), true);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

// --- integration: CLI exit must equal the pure lifecycle-aware verdict --------
// SHORT-CIRCUITED when FORGE_ACCEPT_INNER is set: that env flag means this suite is
// itself running *inside* acceptance.mjs's probeTests() glob run. Re-spawning
// the whole acceptance gate from there would recurse (acceptance -> glob ->
// test_acceptance -> acceptance -> ...) and cost ~4x redundant nested gate runs.
// The outer `node harness/acceptance.mjs` invocation (no flag) still runs it.
// HOST-AGNOSTIC by design: this suite ships VERBATIM into every scaffolded
// project (it is in forge-init's COPIED_FILES), so it drives `node
// harness/acceptance.mjs` against WHATEVER repo it lands in and asserts only the
// invariants that hold for ANY ForgeOS project — CLI/pure-verdict agreement,
// known categorized rows, critical criteria staying visible, and live
// declaration-driven app-test routing when the app suite passes. It must NOT hardcode the
// SOURCE repo's app names (go-taskd / url-shortener) or environment (go
// installed), or it would falsely fail when copied to a scaffold that ships only
// examples/starter/ — turning copy-anywhere into a lie patched over by the INNER
// guard. (The branch below still prevents recursion when this runs inside
// acceptance.mjs's own probeTests glob; it is not what makes the asserts portable.)
test('acceptance CLI exit matches its lifecycle-aware pure verdict', () => {
  if (process.env.FORGE_ACCEPT_INNER) {
    assert.equal(process.env.FORGE_ACCEPT_INNER, '1');
    return;
  }
  const res = spawnSync(process.execPath, [ACCEPT_PATH, '--json'], { encoding: 'utf8' });
  assert.ok([0, 1].includes(res.status), `gate must return a verdict exit; got ${res.status}\n${res.stderr}`);
  const rows = JSON.parse(res.stdout);
  const verdict = decide(rows, readProjectLifecycle());
  assert.equal(res.status, verdict.accepted ? 0 : 1, 'CLI and pure decide() must agree');
  assert.ok(rows.length > LOAD_BEARING.length, 'the aggregate must expose quality + N/A criteria');
  assert.ok(rows.every((r) => [PASS, FAIL, NA].includes(r.status) && r.category),
    'every emitted criterion must carry a known verdict and N/A category');

  const app = rows.find((r) => r.criterion === 'app_test_pass');
  if (app?.status === PASS) {
    assert.match(
      app.detail,
      /\bPASS \(\d+ test\(s\) observed\)/,
      'app tests must expose a positive observed count from their real project command',
    );
  }
  for (const criterion of ['lint', 'coverage', 'build', 'typecheck']) {
    assert.ok(rows.some((r) => r.criterion === criterion), `${criterion} must remain visible`);
  }
});

// --- fail-CLOSED test discovery: a zero-match glob must NOT report green ------
// Pins the gap closed in probeTests' harness/test_*.mjs entry. Depending on the
// Node release, a missing literal/glob either reports "# tests 0" or exits before
// a TAP summary. Neither outcome may become a load-bearing false green.
test('runCountedTest is fail-CLOSED: a zero-match glob is NOT ok (the plugged blind spot)', () => {
  const r = runCountedTest('harness/__no_such_suite_*.mjs', { FORGE_ACCEPT_INNER: '1' });
  assert.equal(r.ok, false, 'a zero-match glob must be fail-closed (would have been a false green pre-fix)');
  assert.ok(r.count === 0 || r.count === null,
    'a zero-match run may report zero or omit TAP, but never a positive count');
  // Belt-and-suspenders: a glob that DOES match real suites stays green with N>0,
  // so the guard rejects only the empty case (no false negative on real suites).
  const real = runCountedTest('harness/arch/test_*.mjs', { FORGE_ACCEPT_INNER: '1' });
  assert.equal(real.ok, true, 'a glob matching real suites must still pass');
  assert.ok(real.count > 0, 'real suites report N>0 discovered tests');
});

// --- fail-CLOSED Python suite discovery (the .mjs/.py asymmetry, now fixed) ---
// probeTests once HARDCODED the two Python suites, so a newly ADDED harness/
// test_*.py was never executed — a red new Python suite shipped while test_pass
// stayed green. runPythonSuites now DISCOVERS them (readdir), fail-closed, mirroring
// the Node globs. These pin: a red discovered suite fails, and an empty / missing-
// required walk is itself a FAIL row (a broken walker can't vacuously pass).
test('runPythonSuites DISCOVERS + runs every test_*.py, fail-CLOSED (the .py blind spot)', () => {
  const dir = mkdtempSync(join(tmpdir(), 'pysuite-'));
  try {
    // Stage the two known suites green + a NEW red one (the previously-ignored case).
    writeFileSync(join(dir, 'test_check.py'), 'def test_green(): pass\n');
    writeFileSync(join(dir, 'test_yaml2json.py'), 'def test_green(): pass\n');
    writeFileSync(join(dir, 'test_zzz_new.py'), 'def test_red(): raise AssertionError("red")\n');
    const { entries, count } = runPythonSuites(dir);
    assert.equal(count, 3, 'all three test_*.py are discovered (pre-fix the new one was invisible)');
    const red = entries.find(([n]) => n === 'test_zzz_new.py');
    assert.deepEqual(red, ['test_zzz_new.py', false], 'the newly added red suite is RUN and fails (was never run pre-fix)');
    assert.ok(entries.some(([, ok]) => ok === false), 'overall NOT all-ok -> probeTests would REJECT');
  } finally { rmSync(dir, { recursive: true, force: true }); }
});

test('runPythonSuites is fail-CLOSED on an empty / missing-required walk (no vacuous pass)', () => {
  const dir = mkdtempSync(join(tmpdir(), 'pyempty-'));
  try {
    const empty = runPythonSuites(dir); // no test_*.py at all
    assert.ok(empty.entries.some(([n, ok]) => ok === false && n.includes('discovery')),
      'an empty walk emits a fail-closed discovery row (a broken walker cannot pass)');
    // A walk that finds suites but MISSES a required one is also fail-closed.
    writeFileSync(join(dir, 'test_only_one.py'), 'def test_green(): pass\n');
    const partial = runPythonSuites(dir);
    assert.ok(partial.entries.some(([n, ok]) => ok === false && n.includes('test_check.py')),
      'missing a required suite (test_check.py) is a fail-closed discovery row');
  } finally { rmSync(dir, { recursive: true, force: true }); }
});

// --- coverage is now a real probe, not a hardcoded N/A in probeNotApplicable --
test('probeNotApplicable is empty now that build/typecheck are project probes', () => {
  const names = probeNotApplicable().map((r) => r.criterion);
  assert.ok(!names.includes('coverage'), 'coverage must NOT be a static N/A anymore');
  assert.deepEqual(names, [], 'no acceptance criterion may be a hardcoded N/A');
});

// --- lifecycle-aware N/A categorisation (the bridge to forge-core's exemption) --
// categorize() is the PURE classifier forge-core's lifecycle-aware matrix relies
// on: a real verdict is APPLICABLE; an N/A is INAPPLICABLE only when its detail
// denotes absence-of-concept, else NO_TOOL (the fail-safe default). These pin the
// exact mapping of every N/A detail string the probes actually emit.
test('categorize: a verdict (PASS/FAIL) is APPLICABLE', () => {
  assert.equal(categorize(PASS, 'anything'), APPLICABLE);
  assert.equal(categorize(FAIL, 'anything'), APPLICABLE);
});

test('categorize: absence-of-concept N/A details -> INAPPLICABLE', () => {
  for (const detail of [
    'no build step (declarative + zero-dep harness)',
    'no source languages detected',
    'no TS sources / type-checker in this repo',
    'no example apps with a test/ dir discovered under examples/',
  ]) {
    assert.equal(categorize(NA, detail), INAPPLICABLE, `inapplicable: ${detail}`);
  }
});

test('categorize: missing/unconfigured-TOOL N/A details -> NO_TOOL', () => {
  for (const detail of [
    'rust: coverage command/tool is not configured',
    'go: adapter has no lint command',
    'go: golangci-lint not installed',
    'js: eslint installed but unconfigured (no project config) — not run',
    'go: go installed but could not run here (no module/tests/config) — not a coverage verdict',
    'go: go produced no parseable coverage % (exit 1) — not a verdict',
    'SCA framework ready; no OSV advisory DB — dependency CVE scan not run, not faked',
  ]) {
    assert.equal(categorize(NA, detail), NO_TOOL, `no_tool: ${detail}`);
  }
});

test('categorize: an unclassifiable N/A is NO_TOOL (fail-safe toward strict)', () => {
  // The conservative default: a detail that matches no inapplicable phrase is
  // treated as a fixable tooling gap, never a free production exemption.
  assert.equal(categorize(NA, 'some unforeseen reason'), NO_TOOL);
  assert.equal(categorize(NA, ''), NO_TOOL);
  assert.equal(categorize(NA, undefined), NO_TOOL);
});

test('withCategory: ADDITIVE — preserves the row and stamps a category', () => {
  const r = withCategory({ criterion: 'build', status: NA, detail: 'no build step here' });
  assert.equal(r.criterion, 'build');
  assert.equal(r.status, NA);
  assert.equal(r.detail, 'no build step here');
  assert.equal(r.category, INAPPLICABLE, 'build with no-build-step detail is inapplicable');
  const structural = withCategory({
    criterion: 'project_test',
    status: NA,
    detail: 'node:no source languages: package.json has no scripts.test',
    category: NO_TOOL,
  });
  assert.equal(structural.category, NO_TOOL, 'structural category must outrank free-form detail');
});

test('collect() stamps a category on every row (the --json bridge payload)', () => {
  // The integration `collect()` runs probes that spawn `node --test`; from inside
  // `node --test` that recurses. So assert the contract on a SYNTHETIC row array put
  // through the same withCategory map collect() applies — proving every row carries
  // an honest category (a verdict is APPLICABLE, an N/A is classified).
  const rows = [
    { criterion: 'test_pass', status: PASS, detail: 'green' },
    { criterion: 'lint', status: NA, detail: 'go: golangci-lint not installed' },
    { criterion: 'build', status: NA, detail: 'no build step (declarative + zero-dep harness)' },
  ].map(withCategory);
  assert.equal(rows[0].category, APPLICABLE);
  assert.equal(rows[1].category, NO_TOOL);
  assert.equal(rows[2].category, INAPPLICABLE);
  assert.ok(rows.every((r) => typeof r.category === 'string' && r.category), 'every row has a category');
});

test('probeCoverage yields a single, honest coverage row (the wired-in probe)', () => {
  // Keep the recursive harness self-test hermetic; collect() owns the one real run.
  const r = probeCoverage(ROOT, noTool);
  assert.equal(r.criterion, 'coverage', 'exactly the coverage criterion');
  assert.ok([PASS, FAIL, NA].includes(r.status), 'coverage status must be an honest verdict');
});

// --- coverage threshold is the project's mode×lifecycle floor, not hardcoded 60 -
test('probeCoverage wires the project mode×lifecycle threshold (the central knob), but an N/A is unchanged by it', () => {
  // The gap closed: the floor flows from .agent/project.yml × modes.yml, NOT the old
  // hardcoded 60. host-AGNOSTIC (this test ships VERBATIM to scaffolded projects of
  // ANY mode×lifecycle): instead of hardcoding the host's number, read the host's OWN
  // project.yml × modes.yml and assert the on-disk resolve equals the pure computation
  // for that exact pair — proving the wire is live without assuming WHICH knob the host
  // is set to (engineering×mvp here -> 80; a balanced×mvp scaffold -> 60; both pass).
  const repoRoot = dirname(fileURLToPath(import.meta.url)).replace(/\/harness$/, '');
  const project = parseRules(readFileSync(join(repoRoot, '.agent', 'project.yml'), 'utf8'));
  const modes = parseRules(readFileSync(join(repoRoot, '.agent', 'policies', 'modes.yml'), 'utf8'));
  const expected = computeCoverageThreshold(modes, project.mode, project.lifecycle);
  assert.equal(resolveCoverageThreshold(repoRoot), expected, `${project.mode}×${project.lifecycle} resolves to its computed floor ${expected}`);
  // HONESTY/backward-compat: the threshold only moves the PASS/FAIL boundary when a
  // tool actually RUNS and emits a %. This repo has no runnable coverage tool, so
  // the criterion is N/A — and changing the floor cannot turn that N/A into a
  // verdict. Pin that: probeCoverage stays N/A regardless of the resolved threshold.
  assert.equal(probeCoverage(ROOT, noTool).status, NA,
    'no runnable tool -> N/A, unaffected by the resolved threshold');
});

test('judgeCoverage honors the resolved threshold at the PASS/FAIL boundary (60 vs 80)', () => {
  // Proof that the resolved floor is load-bearing WHEN a tool runs: a real 75%
  // coverage run PASSES at the balanced floor (60) but FAILS at the engineering
  // floor (80) — exactly the boundary mode×lifecycle is meant to move.
  const ran75 = { ok: true, code: 0, out: 'coverage: 75.0% of statements' };
  assert.equal(judgeCoverage('go', 'go', true, ran75, 60).status, PASS, '75% >= 60 (balanced) PASSES');
  assert.equal(judgeCoverage('go', 'go', true, ran75, 80).status, FAIL, '75% < 80 (engineering) FAILS');
});

test('coverage is not load-bearing and a pre-production no_tool N/A is exempt', () => {
  // Lifecycle invariant: mvp follows the Go policy's missing-tool exemption.
  assert.ok(!LOAD_BEARING.includes('coverage'), 'coverage must stay non-load-bearing');
  const base = allPass([{ criterion: 'coverage', status: NA }]);
  assert.equal(decide(base, 'mvp').accepted, true, 'mvp N/A coverage must not block acceptance');
});

// --- dependency_vulnerabilities (SCA) is real and lifecycle-aware -------------
test('probeSCA yields a single, honest dependency_vulnerabilities row', () => {
  // Like probeCoverage, exercise probeSCA() directly (NOT collect(), which spawns
  // node --test and would re-enter this suite). COPY-ANYWHERE: this test file is
  // itself one of COPIED_FILES, so it must not hardcode THIS repo's DB state —
  // a scaffolded project has no .agent/security/advisories.json (that snapshot is
  // repo-specific data, not part of the universal template) and must honestly get
  // N/A, while this source repo ships a REAL OSV snapshot (harness/sca_fetch.mjs,
  // run against the live OSV API for its one actual dependency, PyYAML — see that
  // file's header for why it's a static, operator-refreshed snapshot rather than a
  // live query on every gate run) and must honestly get PASS. Branch on whether the
  // conventional DB path actually exists on THIS host, exactly like probeSCA itself:
  // same precedence (FORGE_SCA_DB wins if SET, else the conventional path) AND an
  // actual existsSync check (not just "the env var happens to be set" — a
  // FORGE_SCA_DB pointing at a nonexistent file must still resolve to N/A, same
  // as probeSCA's own loadAdvisories does when the path is unreadable).
  const dbPath = process.env.FORGE_SCA_DB || join(ROOT, '.agent', 'security', 'advisories.json');
  const dbPresent = existsSync(dbPath);
  const r = probeSCA();
  assert.equal(r.criterion, 'dependency_vulnerabilities', 'exactly the SCA criterion');
  assert.ok([PASS, FAIL, NA].includes(r.status), 'SCA status must be an honest verdict');
  if (dbPresent) {
    assert.equal(r.status, PASS, 'a real advisory DB with 0 known-vulnerable deps must be PASS, not N/A');
    assert.match(r.detail, /0 known-vulnerable/i, 'PASS detail must say what was actually checked');
  } else {
    assert.equal(r.status, NA, 'no advisory DB on this host -> honest N/A');
    assert.match(r.detail, /not run, not faked/i, 'N/A reason must say it was NOT faked');
  }
});

test('SCA no_tool N/A is exempt before production and blocks production', () => {
  // SCA remains outside the unconditional load-bearing set because copied,
  // immature projects may lack a repository-specific advisory snapshot. The
  // lifecycle policy nevertheless requires that tool/database for production.
  assert.ok(!LOAD_BEARING.includes('dependency_vulnerabilities'));
  const base = allPass([{ criterion: 'dependency_vulnerabilities', status: NA }]);
  assert.equal(decide(base, 'mvp').accepted, true, 'immature projects may exempt missing SCA data');
  const production = decide(base, 'production');
  assert.equal(production.accepted, false, 'production must have an SCA database');
  assert.match(production.line, /dependency_vulnerabilities not satisfied/);
});

test('decide() REJECTS when a SCA vuln is found (DB present + vulnerable dep -> FAIL)', () => {
  // When an advisory DB IS supplied and a dependency matches a vulnerable range,
  // probeSCA returns FAIL and decide()'s normal fail path must block the accept —
  // the honesty mirror of N/A: present+vulnerable BLOCKS, absent stays N/A.
  const base = allPass([{ criterion: 'dependency_vulnerabilities', status: FAIL }]);
  const v = decide(base);
  assert.equal(v.accepted, false, 'a SCA FAIL must block accept');
  assert.match(v.line, /dependency_vulnerabilities failed/);
});

test('probeSCA with a real OSV DB (via FORGE_SCA_DB) DETECTS a planted vuln -> FAIL', () => {
  // End-to-end through the acceptance probe: a temp project with a vulnerable
  // go.mod dep + an OSV advisory DB pointed at by FORGE_SCA_DB must yield a FAIL
  // whose detail names the advisory id + severity. This is the gate-level
  // anti-stub proof — the probe is wired to the real matching engine, not a stub.
  const dir = mkdtempSync(join(tmpdir(), 'sca-acc-'));
  const prev = process.env.FORGE_SCA_DB;
  try {
    writeFileSync(join(dir, 'go.mod'), 'module x\ngo 1.26\nrequire (\n\texample.com/vuln/pkg v1.3.0\n)\n');
    const dbPath = join(dir, 'osv.json');
    writeFileSync(dbPath, JSON.stringify([{
      id: 'GHSA-acc-0001', package: 'example.com/vuln/pkg', ecosystem: 'Go',
      vulnerable: { introduced: 'v1.2.0', fixed: 'v1.4.0' }, severity: 'HIGH',
    }]));
    process.env.FORGE_SCA_DB = dbPath;
    const r = probeSCA(dir);
    assert.equal(r.status, FAIL, 'a vulnerable dep with a DB present must FAIL');
    assert.match(r.detail, /GHSA-acc-0001/, 'detail names the advisory id');
    assert.match(r.detail, /HIGH/, 'detail names the severity');
  } finally {
    if (prev === undefined) delete process.env.FORGE_SCA_DB; else process.env.FORGE_SCA_DB = prev;
    rmSync(dir, { recursive: true, force: true });
  }
});

// --- unit: decide() is a pure verdict over a results array -------------------
test('decide() returns REJECTED when any criterion FAILs', () => {
  const v = decide(allPass([{ criterion: 'arch_violations', status: FAIL }, { criterion: 'coverage', status: NA }]));
  assert.equal(v.accepted, false);
  assert.equal(v.failed, 1);
  assert.match(v.line, /forge-accept: REJECTED — .*arch_violations failed/);
});

test('decide() returns ACCEPTED when load-bearing PASS and the rest are PASS or N-A', () => {
  const v = decide(allPass([{ criterion: 'lint', status: NA }, { criterion: 'build', status: NA }]));
  assert.equal(v.accepted, true);
  assert.equal(v.failed, 0);
  assert.equal(v.line, 'forge-accept: ACCEPTED');
});

test('decide() REJECTS when the app suite (app_test_pass) FAILs', () => {
  // Guards the structural fix: a regressed url-shortener app must block accept.
  const v = decide(allPass([{ criterion: 'app_test_pass', status: FAIL }]));
  assert.equal(v.accepted, false);
  assert.equal(v.failed, 1);
  assert.match(v.line, /forge-accept: REJECTED — .*app_test_pass failed/);
});

test('decide() names multiple failures in the REJECTED message', () => {
  const v = decide(allPass([
    { criterion: 'test_pass', status: FAIL },
    { criterion: 'arch_violations', status: FAIL },
  ]));
  assert.equal(v.accepted, false);
  assert.match(v.line, /test_pass failed/);
  assert.match(v.line, /arch_violations failed/);
});

// --- P10: load-bearing criteria must be PRESENT and PASS ---------------------
test('decide() REJECTS when a load-bearing criterion is missing entirely', () => {
  // Only three of the six load-bearing criteria present (no app_test_pass).
  const results = [row('test_pass', PASS), row('complexity_violations', PASS), row('arch_violations', PASS)];
  const v = decide(results);
  assert.equal(v.accepted, false, 'a missing load-bearing criterion must block accept');
  assert.match(v.line, /app_test_pass not satisfied \(absent\)/);
});

test('decide() REJECTS when a load-bearing criterion is N-A (not merely not-FAIL)', () => {
  // complexity surfaced as N/A — "not FAIL" must NOT be enough to accept.
  const v = decide(allPass([{ criterion: 'complexity_violations', status: NA }]));
  assert.equal(v.accepted, false, 'an N/A load-bearing criterion must block accept');
  assert.match(v.line, /complexity_violations not satisfied \(N-A\)/);
});

test('decide() hard-rejects an unknown status value', () => {
  const v = decide(allPass([{ criterion: 'coverage', status: 'MAYBE' }]));
  assert.equal(v.accepted, false, 'an unrecognized status must be a hard reject');
  assert.match(v.line, /coverage bad status/);
});

test('decide() requires one exact row for every acceptance criterion', () => {
  const missing = allPass().filter((item) => item.criterion !== 'build');
  assert.match(decide(missing).line, /build absent/);
  const duplicate = allPass();
  duplicate.push({ ...duplicate[0] });
  assert.match(decide(duplicate).line, /test_pass duplicated/);
  const extra = allPass();
  extra[0] = { ...extra[0], accepted: true };
  assert.match(decide(extra).line, /non-exact fields/);
  const mismatch = allPass();
  mismatch[0] = { ...mismatch[0], category: NO_TOOL };
  assert.match(decide(mismatch).line, /status\/category mismatch/);
});

test('decide() REJECTS empty results (zero criteria prove nothing)', () => {
  const v = decide([]);
  assert.equal(v.accepted, false);
  assert.match(v.line, /no criteria evaluated/);
});

// --- honesty invariant: N/A is NOT counted as a pass / as satisfied ----------
test('decide() does NOT count N-A as passed', () => {
  const results = [row('coverage', NA), row('lint', NA), row('build', NA)];
  const v = decide(results);
  // All N/A: zero passes (so N/A cannot masquerade as satisfaction).
  assert.equal(v.passed, 0, 'N/A must not inflate the pass count');
  assert.equal(v.na, 3);
  // It is not ACCEPTED here only because the load-bearing criteria are absent —
  // N/A itself never FAILs, but it also never satisfies a required criterion.
  assert.equal(v.failed, 0);
});

test('decide() keeps pass and n/a tallies separate', () => {
  const results = [row('test_pass', PASS), row('coverage', NA), row('lint', NA)];
  const v = decide(results);
  assert.equal(v.passed, 1, 'only the real PASS counts toward passed');
  assert.equal(v.na, 2, 'N/A tallied separately, not folded into passed');
});
