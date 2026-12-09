// Tests for harness/scaffold/forge-init.mjs (node:test, zero external deps).
// Run: node --test harness/scaffold/test_forge-init.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import {
  existsSync, lstatSync, mkdirSync, mkdtempSync, readFileSync,
  readdirSync, rmSync, symlinkSync, writeFileSync,
} from 'node:fs';
import { dirname, join, relative, resolve, sep } from 'node:path';
import { fileURLToPath } from 'node:url';
import { tmpdir } from 'node:os';
import {
  COPIED_FILES, GOVERNANCE_DIRS, HARNESS_NOT_COPIED,
  PROJECT_INSTANCE_FILES, SCAFFOLD_STATE_FILE,
} from './forge-init.mjs';
import { COPIED_VERBATIM } from './forge-init-test-assets.mjs';
import { assertStrictReviewerScaffold } from './strict-reviewer-scaffold-verification.mjs';
import { assertGraphSnapshotScaffold } from './graph-snapshot-upgrade-verification.mjs';
import { assertADRV2Scaffold } from './adr-v2-upgrade-verification.mjs';
import { assertCapabilityRegistryScaffold } from './capability-registry-upgrade-verification.mjs';
import { assertOwnershipProjectionScaffold } from './ownership-projection-upgrade-verification.mjs';
import { assertProjectSnapshotScaffold } from './project-snapshot-upgrade-verification.mjs';
import { assertContextEngineeringScaffold } from './context-engineering-upgrade-verification.mjs';
import { assertEvidenceClaimScaffold } from './evidence-claim-upgrade-verification.mjs';
import { assertPolicyAuthorityScaffold } from './policy-authority-upgrade-verification.mjs';
import { assertADRGovernanceScaffold } from './adr-governance-upgrade-verification.mjs';
import {
  assertKnowledgeGraphCurationScaffold,
} from './knowledge-graph-curation-upgrade-verification.mjs';
import { assertChangeImpactCostRiskScaffold } from './change-impact-cost-risk-upgrade-verification.mjs';
import { assertWorkIntentScaffold } from './work-intent-upgrade-verification.mjs';
import { assertAuthenticatedADRApprovalScaffold } from './authenticated-adr-approval-upgrade-verification.mjs';
import { assertAuthenticatedADRLifecycleScaffold } from './authenticated-adr-lifecycle-upgrade-verification.mjs';
import {
  assertAuthenticatedADRLifecycleAuthorityEvidenceScaffold,
} from './authenticated-adr-lifecycle-authority-evidence-upgrade-verification.mjs';
import { assertLegacyGovernanceReadImportScaffold } from './legacy-governance-read-import-upgrade-verification.mjs';
import { assertKernelOperationalReferenceScaffold } from './kernel-operational-reference-upgrade-verification.mjs';
import { assertKernelDecisionReferenceScaffold } from './kernel-decision-reference-upgrade-verification.mjs';
import { assertDecisionCapsuleStructuralReplayScaffold } from './decision-capsule-structural-replay-upgrade-verification.mjs';
import { assertChangeIntakeOrchestrationScaffold } from './change-intake-orchestration-upgrade-verification.mjs';
import { assertAuthorizedTransactionSpecUnsignedProjectionScaffold } from './authorized-transaction-spec-unsigned-projection-upgrade-verification.mjs';
import { assertProposalBoundGrantRequestScaffold } from './proposal-bound-grant-request-upgrade-verification.mjs';
import { assertGrantRequestSetScaffold } from './grant-request-set-upgrade-verification.mjs';
import { assertPlanningOwnerGraphScaffold } from './planning-capability-owner-graph-snapshot-upgrade-verification.mjs';
// This test is two levels below the repository root; the integrity walk starts
// at the real harness directory and includes this scaffold sub-package.
const SCAFFOLD_DIR = dirname(fileURLToPath(import.meta.url));
const HARNESS_DIR = dirname(SCAFFOLD_DIR);
const SOURCE_ROOT = dirname(HARNESS_DIR);
const INIT_PATH = join(SCAFFOLD_DIR, 'forge-init.mjs');
// Run forge-init as a child process; returns spawnSync result.
function runInit(args) {
  return spawnSync(process.execPath, [INIT_PATH, ...args], { encoding: 'utf8' });
}
// pyYamlAvailable: does the `python3` that the generated project's acceptance
// would invoke (resolved from `cwd`) have PyYAML? check.py exits 2 without it,
// failing arch_violations + test_pass — an ENVIRONMENT prerequisite (the CI
// installs it), not a scaffold defect. We probe so the ACCEPTED assertion is
// deterministic everywhere: skipped-with-reason when PyYAML is absent, asserted
// when present. Either way the copy/structure assertions always run.
function pyYamlAvailable(cwd) {
  const r = spawnSync('python3', ['-c', 'import yaml'], { cwd, encoding: 'utf8' });
  return r.status === 0;
}
// GENERATED files (project identity + CC adapter + CI + seed app) — present, not
// byte-equal to any source.
const GENERATED_FILES = [
  join('.agent', 'PROJECT.md'),
  join('.agent', 'ROADMAP.md'),
  join('.agent', 'CURRENT_SPRINT.md'),
  join('.agent', 'project.yml'),
  'CLAUDE.md',
  join('.github', 'workflows', 'forge.yml'),
  join('examples', 'starter', 'package.json'),
  join('examples', 'starter', 'src', 'greet.mjs'),
  join('examples', 'starter', 'test', 'greet.test.mjs'),
  'README.md',
  '.gitignore',
  SCAFFOLD_STATE_FILE,
];
// Extract inline and reference-style Markdown destinations. This deliberately
// checks file reachability only: fragment correctness belongs to a Markdown
// linter, while scaffold integrity must prove every copied local file target is
// present in the generated project. `url` is the documented placeholder used by
// the researcher role card for per-result citations, not a repository path.
function markdownDestinations(markdown) {
  const destinations = [];
  for (const match of markdown.matchAll(/!?\[[^\]\n]*\]\(([^)\n]+)\)/g)) {
    destinations.push(match[1]);
  }
  for (const match of markdown.matchAll(/^\s*\[[^\]\n]+\]:\s*(\S+)/gm)) {
    destinations.push(match[1]);
  }
  return destinations;
}
function localMarkdownTarget(rawDestination) {
  let destination = rawDestination.trim();
  if (destination.startsWith('<')) {
    const closing = destination.indexOf('>');
    if (closing === -1) return null;
    destination = destination.slice(1, closing);
  } else {
    destination = destination.split(/\s+(?=["'])/, 1)[0];
  }
  if (
    destination === ''
    || destination.toLowerCase() === 'url'
    || destination.startsWith('#')
    || destination.startsWith('/')
    || destination.startsWith('//')
    || /^[A-Za-z][A-Za-z0-9+.-]*:/.test(destination)
  ) return null;
  const withoutFragment = destination.split('#', 1)[0].split('?', 1)[0];
  if (withoutFragment === '') return null;
  try {
    return decodeURIComponent(withoutFragment);
  } catch {
    return withoutFragment;
  }
}
function copiedMarkdownLinkIssues(target) {
  const state = JSON.parse(readFileSync(join(target, SCAFFOLD_STATE_FILE), 'utf8'));
  assert.ok(Array.isArray(state.copied), `${SCAFFOLD_STATE_FILE} must contain copied[]`);
  const targetRoot = resolve(target);
  const issues = [];
  for (const rel of state.copied.filter((path) => path.endsWith('.md'))) {
    const source = join(targetRoot, rel);
    const markdown = readFileSync(source, 'utf8');
    for (const rawDestination of markdownDestinations(markdown)) {
      const local = localMarkdownTarget(rawDestination);
      if (local === null) continue;
      const destination = resolve(dirname(source), local);
      const staysInsideTarget = destination === targetRoot
        || destination.startsWith(`${targetRoot}${sep}`);
      if (!staysInsideTarget || !existsSync(destination)) {
        issues.push(`${rel} -> ${rawDestination}`);
      }
    }
  }
  return issues;
}
test('forge-init scaffolds COMPLETE governance and the project is ACCEPTED', (t) => {
  const dir = mkdtempSync(join(tmpdir(), 'forge-init-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const target = join(dir, 'proj');
  const res = runInit([target, '--name', 'acme-svc']);
  assert.equal(res.status, 0, `init exit 0 expected; stderr:\n${res.stderr}`);
  // (1) every copied + generated file exists.
  for (const rel of [...COPIED_VERBATIM, ...GENERATED_FILES]) {
    assert.ok(existsSync(join(target, rel)), `missing scaffolded file: ${rel}`);
  }
  // (2) project identity carries the --name.
  assert.match(readFileSync(join(target, '.agent', 'project.yml'), 'utf8'), /acme-svc/);
  assert.match(
    readFileSync(join(target, '.agent', 'project.yml'), 'utf8'),
    /repository_flavor: scaffolded_project/,
  );
  assert.match(readFileSync(join(target, '.agent', 'PROJECT.md'), 'utf8'), /acme-svc/);
  assert.match(readFileSync(join(target, 'CLAUDE.md'), 'utf8'), /acme-svc/);
  const scaffoldState = JSON.parse(readFileSync(join(target, SCAFFOLD_STATE_FILE), 'utf8'));
  assert.equal(lstatSync(join(target, SCAFFOLD_STATE_FILE)).mode & 0o777, 0o600);
  for (const rel of COPIED_VERBATIM.filter((path) => !PROJECT_INSTANCE_FILES.includes(path))) {
    assert.equal(scaffoldState.copied.includes(rel), true, `${rel} must enter the upgrade ledger`);
  }
  for (const rel of PROJECT_INSTANCE_FILES) {
    assert.ok(existsSync(join(target, rel)), `missing project instance: ${rel}`);
    assert.equal(scaffoldState.copied.includes(rel), false, `${rel} must not enter the upgrade ledger`);
  }
  assertStrictReviewerScaffold(target);
  assertGraphSnapshotScaffold(target);
  assertADRV2Scaffold(target);
  assertCapabilityRegistryScaffold(target);
  assertOwnershipProjectionScaffold(target);
  assertProjectSnapshotScaffold(target);
  assertContextEngineeringScaffold(target);
  assertEvidenceClaimScaffold(target);
  assertPolicyAuthorityScaffold(target);
  assertADRGovernanceScaffold(target);
  assertKnowledgeGraphCurationScaffold(target);
  assertChangeImpactCostRiskScaffold(target);
  assertWorkIntentScaffold(target);
  assertAuthenticatedADRApprovalScaffold(target);
  assertAuthenticatedADRLifecycleScaffold(target);
  assertAuthenticatedADRLifecycleAuthorityEvidenceScaffold(target);
  assertLegacyGovernanceReadImportScaffold(target);
  assertKernelOperationalReferenceScaffold(target);
  assertKernelDecisionReferenceScaffold(target);
  assertDecisionCapsuleStructuralReplayScaffold(target);
  assertChangeIntakeOrchestrationScaffold(target);
  assertAuthorizedTransactionSpecUnsignedProjectionScaffold(target);
  assertProposalBoundGrantRequestScaffold(target);
  assertGrantRequestSetScaffold(target);
  assertPlanningOwnerGraphScaffold(target);
  // (3) the generated CI gate runs `forge accept` (acceptance.mjs).
  assert.match(
    readFileSync(join(target, '.github', 'workflows', 'forge.yml'), 'utf8'),
    /node harness\/acceptance\.mjs/,
  );
  assert.match(
    readFileSync(join(target, '.github', 'workflows', 'forge.yml'), 'utf8'),
    /node-version: '22'/,
    'generated CI must satisfy harness/package.json node >=22',
  );
  // (4) every verbatim-copied file (enforcers + full harness + assets) is
  // byte-identical to its source — the fresh project inherits the REAL tools and
  // governance, not a fork.
  for (const rel of COPIED_VERBATIM) {
    assert.deepEqual(
      readFileSync(join(target, rel)),
      readFileSync(join(SOURCE_ROOT, rel)),
      `copied ${rel} must be byte-identical to source`,
    );
  }
  // (4b) Copied Markdown links must resolve inside the scaffold.
  assert.deepEqual(
    copiedMarkdownLinkIssues(target),
    [],
    'copied Markdown contains dangling or escaping local links',
  );
  assert.doesNotMatch(
    readFileSync(join(target, '.agent', 'skills', 'evidence-claim-management.md'), 'utf8'),
    /docs\/adr\/0037-capability-centric-ai-engineering-operating-model\.md/,
  );
  const journalSkillPath = join(target, '.agent', 'skills', 'evidence-claim-management.md');
  const journalSkill = readFileSync(journalSkillPath, 'utf8');
  assert.match(journalSkill, /forge-runtime governance journal show/);
  assert.match(journalSkill, /not_executed/);
  assert.match(journalSkill, /GateObservedWith/);
  assert.match(journalSkill, /PURE_CONTRACT_FIXTURE/);
  assert.match(journalSkill, /OBSERVED_LOCAL_GO_PACKAGE_DEPENDENCY_GRAPH/);
  assert.match(journalSkill, /forge-runtime governance journal view/);
  assert.match(journalSkill, /forge-runtime governance journal conflicts/);
  assert.match(journalSkill, /forge-runtime governance journal validation-jobs/);
  assert.match(journalSkill, /--as-of-unix-ms/);
  assert.match(journalSkill, /semantic_projection_only_no_truth_or_authority/);
  assert.doesNotMatch(journalSkill, /\bforge governance journal\b/);
  const semanticSelfTest = join(
    target, 'harness', 'governance_engineering', 'test_semantic_view.py',
  );
  assert.ok(existsSync(semanticSelfTest), 'semantic-view adversarial self-test must be copied');
  const semanticTest = spawnSync(
    'python3', ['-B', 'harness/governance_engineering/test_semantic_view.py'],
    { cwd: target, encoding: 'utf8' },
  );
  assert.equal(
    semanticTest.status, 0,
    `copied semantic-view self-test must pass\n${semanticTest.stdout}\n${semanticTest.stderr}`,
  );
  const semanticCheck = spawnSync(
    'python3', ['-B', 'harness/governance_engineering/semantic_view.py', '.'],
    { cwd: target, encoding: 'utf8' },
  );
  assert.equal(semanticCheck.status, 0, `${semanticCheck.stdout}\n${semanticCheck.stderr}`);
  assert.match(semanticCheck.stdout, /semantic-view-check: PASS/);
  const bootstrapGrantCheck = spawnSync(
    'python3', ['-S', '-B', 'harness/bootstrap_grant_issuance_contract/check.py', '--golden', '.'],
    { cwd: target, encoding: 'utf8' },
  );
  assert.equal(
    bootstrapGrantCheck.status, 0,
    `${bootstrapGrantCheck.stdout}\n${bootstrapGrantCheck.stderr}`,
  );
  assert.match(bootstrapGrantCheck.stdout, /Ed25519 NOT authenticated/);
  const executionCheck = spawnSync(
    'python3', ['-S', '-B', 'harness/bootstrap_repo_read_execution_contract/check.py', '--golden', '.'],
    { cwd: target, encoding: 'utf8' },
  );
  assert.equal(
    executionCheck.status, 0,
    `${executionCheck.stdout}\n${executionCheck.stderr}`,
  );
  assert.match(executionCheck.stdout, /effect NOT authenticated/);
  const approvalCheck = spawnSync(
    'python3', ['-B', 'harness/approval_record_contract_check.py', '--golden', '.'],
    { cwd: target, encoding: 'utf8' },
  );
  assert.equal(
    approvalCheck.status, 0,
    `${approvalCheck.stdout}\n${approvalCheck.stderr}`,
  );
  assert.match(approvalCheck.stdout, /declarations only; no authority/);
  const transitionCheck = spawnSync(
    'python3', ['-B', 'harness/transition_receipt_contract_check.py', '--golden', '.'],
    { cwd: target, encoding: 'utf8' },
  );
  assert.equal(
    transitionCheck.status, 0,
    `${transitionCheck.stdout}\n${transitionCheck.stderr}`,
  );
  assert.match(transitionCheck.stdout, /declarations only; no transition authority/);
  const knowledgeUpdateCheck = spawnSync(
    'python3', ['-B', 'harness/knowledge_update_proposal_contract_check.py', '--golden', '.'],
    { cwd: target, encoding: 'utf8' },
  );
  assert.equal(
    knowledgeUpdateCheck.status, 0,
    `${knowledgeUpdateCheck.stdout}\n${knowledgeUpdateCheck.stderr}`,
  );
  assert.match(knowledgeUpdateCheck.stdout, /declarations only; no adoption or apply authority/);
  const impactPrescanCheck = spawnSync(
    'python3', ['-B', 'harness/local_go_package_impact_prescan_contract_check.py',
      '--golden', '.'],
    { cwd: target, encoding: 'utf8' },
  );
  assert.equal(
    impactPrescanCheck.status, 0,
    `${impactPrescanCheck.stdout}\n${impactPrescanCheck.stderr}`,
  );
  assert.match(impactPrescanCheck.stdout, /system impact unknown; no authority/);
  const copiedRuntime = scaffoldState.copied.some((rel) => rel.startsWith('forge-runtime/'));
  assert.equal(copiedRuntime, false, 'scaffold must not install the Rust runtime');
  const copiedForgeCoreRuntime = scaffoldState.copied.some(
    (rel) => rel === 'forge-core' || rel.startsWith('forge-core/'),
  );
  assert.equal(copiedForgeCoreRuntime, false,
    'scaffold must not install any Catalyst-only Go producer runtime');
  assert.equal(existsSync(join(target, 'forge-kernel')), false,
    'scaffold must not install forge-kernel, trust roots, keys, or runtime state');
  assert.equal(existsSync(join(target, 'forge')), false,
    'scaffold must not install or replace the host forge executable');
  if (process.env.FORGE_ACCEPT_INNER) return;
  // (5) Run the full acceptance gate; only its external PyYAML prerequisite may skip.
  if (!pyYamlAvailable(target)) {
    t.skip('PyYAML unavailable to python3 — acceptance ACCEPTED assertion skipped (env prereq; CI installs it)');
    return;
  }
  const acc = spawnSync(process.execPath, ['harness/acceptance.mjs'], { cwd: target, encoding: 'utf8' });
  assert.equal(
    acc.status, 0,
    `fresh project must be ACCEPTED; exit ${acc.status}\nstdout:\n${acc.stdout}\nstderr:\n${acc.stderr}`,
  );
  assert.match(acc.stdout, /forge-accept: ACCEPTED/);
  // The six load-bearing criteria are REAL PASSes (not faked, not N/A).
  for (const crit of [
    'test_pass', 'app_test_pass', 'complexity_violations',
    'arch_violations', 'architecture', 'security_findings',
  ]) {
    assert.match(acc.stdout, new RegExp(`\\[PASS\\] ${crit}`), `${crit} must PASS in the fresh project`);
  }
  // Coverage is PASS when installed/runnable, otherwise remains an honest N/A.
  assert.match(acc.stdout, /\[(?:PASS|N-A )\] coverage/);
  assert.match(acc.stdout, /\[N-A \] build/);
});
test('forge-init refuses to clobber a non-empty .agent without --force; --force succeeds', (t) => {
  const dir = mkdtempSync(join(tmpdir(), 'forge-init-force-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const target = join(dir, 'proj');
  const first = runInit([target, '--name', 'acme-svc']);
  assert.equal(first.status, 0, `first init exit 0; stderr:\n${first.stderr}`);
  // re-init without --force is refused (non-zero) when .agent exists.
  const reinit = runInit([target, '--name', 'acme-svc']);
  assert.notEqual(reinit.status, 0, 're-init without --force must fail');
  assert.match(reinit.stderr, /--force/);
  // ...and --force succeeds.
  const forced = runInit([target, '--name', 'acme-svc', '--force']);
  assert.equal(forced.status, 0, `--force re-init must succeed; stderr:\n${forced.stderr}`);
});
test('forge-init preflights README/CI conflicts before writing anything', (t) => {
  const dir = mkdtempSync(join(tmpdir(), 'forge-init-conflict-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const target = join(dir, 'proj');
  const ci = join(target, '.github', 'workflows', 'forge.yml');
  mkdirSync(dirname(ci), { recursive: true });
  writeFileSync(join(target, 'README.md'), '# user readme\n');
  writeFileSync(ci, 'name: user-ci\n');
  const res = runInit([target, '--name', 'must-not-clobber']);
  assert.notEqual(res.status, 0, 'conflicting target must fail without --force');
  assert.match(res.stderr, /scaffold conflict/);
  assert.match(res.stderr, /README\.md/);
  assert.equal(readFileSync(join(target, 'README.md'), 'utf8'), '# user readme\n');
  assert.equal(readFileSync(ci, 'utf8'), 'name: user-ci\n');
  assert.equal(existsSync(join(target, '.agent')), false, 'preflight must happen before first write');
  assert.equal(existsSync(join(target, 'harness')), false, 'no copied harness may leak on failure');
});
test('forge-init refuses symlinked destination ancestors even with --force', (t) => {
  const dir = mkdtempSync(join(tmpdir(), 'forge-init-symlink-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const target = join(dir, 'proj');
  const outside = join(dir, 'outside');
  mkdirSync(target, { recursive: true });
  mkdirSync(outside, { recursive: true });
  symlinkSync(outside, join(target, '.github'));
  const res = runInit([target, '--name', 'unsafe-link', '--force']);
  assert.notEqual(res.status, 0);
  assert.match(res.stderr, /unsafe symlink path.*\.github/i);
  assert.equal(existsSync(join(outside, 'workflows')), false, 'init must not write through the link');
});
test('forge-init refuses a symlink target and a symlink destination leaf', (t) => {
  const dir = mkdtempSync(join(tmpdir(), 'forge-init-target-link-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const outside = join(dir, 'outside');
  const target = join(dir, 'project-link');
  mkdirSync(outside);
  symlinkSync(outside, target);
  const linkedTarget = runInit([target, '--name', 'unsafe-target', '--force']);
  assert.notEqual(linkedTarget.status, 0);
  assert.match(linkedTarget.stderr, /unsafe symlink path.*target directory/i);
  assert.equal(readdirSync(outside).length, 0, 'a symlink target must remain untouched');
  rmSync(target);
  mkdirSync(target);
  const outsideReadme = join(outside, 'README.md');
  writeFileSync(outsideReadme, '# external\n');
  symlinkSync(outsideReadme, join(target, 'README.md'));
  const linkedLeaf = runInit([target, '--name', 'unsafe-leaf', '--force']);
  assert.notEqual(linkedLeaf.status, 0);
  assert.match(linkedLeaf.stderr, /unsafe symlink path.*README\.md/i);
  assert.equal(readFileSync(outsideReadme, 'utf8'), '# external\n');
});
test('forge-init refuses a symlinked parent above the target directory', (t) => {
  const dir = mkdtempSync(join(tmpdir(), 'forge-init-parent-link-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const realParent = join(dir, 'real-parent');
  const linkedParent = join(dir, 'linked-parent');
  mkdirSync(realParent);
  symlinkSync(realParent, linkedParent);
  const res = runInit([join(linkedParent, 'project'), '--name', 'unsafe-parent', '--force']);
  assert.notEqual(res.status, 0);
  assert.match(res.stderr, /unsafe symlink path.*target directory/i);
  assert.equal(readdirSync(realParent).length, 0, 'init must not create through a linked parent');
});
// --- MANIFEST-INTEGRITY guard: COPIED_FILES must not drift from harness/ ------
// The blind spot this closes: COPIED_FILES is a HAND-MAINTAINED list with no
// guard that it stays in sync as harness/ grows. It already drifted — the real
// test_enforce.mjs (which pins the warn|block enforce middle, a module that IS
// copied) was dropped, so every scaffold silently ran less coverage. This walks
// harness/ and asserts EVERY source file is either copied, covered by a copied
// GOVERNANCE_DIR tree, or on the explicit HARNESS_NOT_COPIED whitelist — one
// guard that both fixes the drift and prevents the next regression.
// Recursively collect harness/ source files (.mjs/.py/.yml), returned as paths
// RELATIVE to SOURCE_ROOT (e.g. "harness/arch/scan.mjs") so they line up with
// the manifest's join('harness', ...) entries. Skips __pycache__ and READMEs
// (human-only prose, intentionally never copied — matches copyTree's skip).
function walkHarnessSources(dir = HARNESS_DIR) {
  const out = [];
  for (const ent of readdirSync(dir, { withFileTypes: true })) {
    if (ent.name === '__pycache__') continue;
    const abs = join(dir, ent.name);
    if (ent.isDirectory()) { out.push(...walkHarnessSources(abs)); continue; }
    if (!/\.(mjs|py|yml)$/.test(ent.name)) continue; // README.md etc. omitted
    out.push(relative(SOURCE_ROOT, abs));
  }
  return out;
}
// Is relPath covered by one of the copied GOVERNANCE_DIRS trees? (Future-proofs
// the guard if a harness asset ever moves under a copied .agent/ subtree.)
const underGovernanceDir = (relPath) =>
  GOVERNANCE_DIRS.some((d) => relPath === d || relPath.startsWith(d + sep));
test('COPIED_FILES has no drift: every harness source is copied or whitelisted', () => {
  const copied = new Set(COPIED_FILES);
  const whitelist = new Set(HARNESS_NOT_COPIED);
  const sources = walkHarnessSources();
  // Sanity: the walk actually found files (guards against a broken walker
  // vacuously passing) and the known drift fixture is now present in the manifest.
  assert.ok(sources.length > 10, `walk should find the harness sources; got ${sources.length}`);
  assert.ok(copied.has(join('harness', 'test_enforce.mjs')), 'the previously-dropped test_enforce.mjs must now be in COPIED_FILES');
  const missing = sources.filter(
    (rel) => !copied.has(rel) && !whitelist.has(rel) && !underGovernanceDir(rel),
  );
  assert.deepEqual(
    missing, [],
    `harness source(s) neither in COPIED_FILES nor whitelisted (drift — a scaffold ` +
    `would silently miss these):\n  ${missing.join('\n  ')}`,
  );
  // Honesty the other direction: the whitelist must name only REAL, present files
  // and must remain disjoint from copied files. A stale or copied whitelist entry
  // would hide a genuinely-missing ownership decision.
  for (const rel of whitelist) {
    assert.ok(existsSync(join(SOURCE_ROOT, rel)), `whitelisted ${rel} must exist (stale whitelist entry)`);
    assert.ok(!copied.has(rel), `whitelisted ${rel} must not also be copied`);
  }
});
test('forge-init exits non-zero on missing required args', () => {
  const noName = runInit([join(tmpdir(), 'forge-init-noname')]);
  assert.equal(noName.status, 2, 'missing --name must exit 2');
  assert.match(noName.stderr, /--name/);
  const noTarget = runInit(['--name', 'x']);
  assert.equal(noTarget.status, 2, 'missing <target-dir> must exit 2');
  assert.match(noTarget.stderr, /target-dir/);
});
