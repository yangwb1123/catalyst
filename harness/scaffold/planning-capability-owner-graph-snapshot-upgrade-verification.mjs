import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { lstatSync, readdirSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

import { COPIED_FILES, SCAFFOLD_STATE_FILE } from './copy-manifest.mjs';
import { OWNERSHIP_PROJECTION_EXPECTED_FILES } from './ownership-projection-copy-fragment.mjs';
import { PROJECT_SNAPSHOT_EXPECTED_FILES } from './project-snapshot-copy-fragment.mjs';
import {
  PLANNING_OWNER_GRAPH_ADVERSARIAL_TEST, PLANNING_OWNER_GRAPH_CHECKER,
  PLANNING_OWNER_GRAPH_EXPECTED_FILES, PLANNING_OWNER_GRAPH_GOVERNANCE_TEST,
  PLANNING_OWNER_GRAPH_PACKAGE, PLANNING_OWNER_GRAPH_PACKAGE_NAMES,
  PLANNING_OWNER_GRAPH_SEMANTIC_TEST,
} from './planning-capability-owner-graph-snapshot-copy-fragment.mjs';
import { REGISTRY_V45_POLICY_SHA256, registryV44PinBytes } from './transaction-preflight-source/v44-projection.mjs';
import {
  assertNoSymlinkComponents, assertSafeRegularFile,
  assertSafeSourceProjection, readFileNoFollow,
} from './scaffold-fs.mjs';

const SOURCE_ROOT = dirname(dirname(dirname(fileURLToPath(import.meta.url))));
const POLICY = join('.agent', 'engineering', 'governance-contracts.yml');
const DETECTORS = join('.agent', 'engineering', 'detectors.yml');
const CANDIDATE_KEY = 'planning_capability_owner_graph_snapshot_v1_candidate_contract';

export const PLANNING_OWNER_GRAPH_PRIOR_DEPENDENCY_FILES = Object.freeze([
  ...OWNERSHIP_PROJECTION_EXPECTED_FILES, ...PROJECT_SNAPSHOT_EXPECTED_FILES,
]);

const SOURCE_SHA256 = Object.freeze([
  '0946aeeb2c8cf8f599335f44b48c860e5504b9bbb5c38b266c3cdf9a4aef7376', // ADR-0138
  'ad78e86ecd84c855491088ce6b7fb8de3f652e09dfff20bc940e7bd8e21e7688', // schema
  'cf2be5e8bec4269106fe8f4e4f79a98a9969ebc37be9526861c3886129e15868', // golden
  'd5a718943a6af0d5872f6a464bb3698eeba48ca843ceba141ed4df24ef2aa519', // __init__.py
  'd11c400e218da1aa9bdf6144dd1d3e074c1d93634c7f51117f85cc0d72f40e58', // codec.py
  '0470a31cefe7c05ffd5afaefd489a976eddc843393352f86ce1d28f4914b0ad4', // constants.py
  'a7e98ca44f7e215c2c452fcabc5a45f8fa7ce3f9bbaa54d12f3ccc2e62450ce8', // coverage.py
  '73f64c099fe5b4c3abf709f895cf9689fe5e44a01774bcf7806418b1afce6d53', // derive.py
  '6cccdec76fb6df6e5c957004a0751a29f6ad7b80403f0e3922ee0f0c2fa31914', // edges.py
  '4e41ce331b364746664b3fb6d7046d76bc113614b86f2ab129d7a80ddc446aa9', // fixture.py
  '66ac72b0672a8041c70b3214933aef9f7baa6745e564f7c1cabb531eedb4ad7f', // inputs.py
  'e37af7a8e982fcc4e31a00305654ee886ff1c9bf36eee72f73321de0efdc531a', // nodes.py
  '55ed12a331b991c0b30fdaedfaf9520944114f6ea44ddfe426246233a2f13504', // provenance.py
  'f7076c11ed041614d3a5dfdeef3c75d55efe085598001338e6e0c5467bf4c10d', // records.py
  'd9ffc4f8738fcd744b69b30ed7834f2f6037fd8d8e95d7cb3685d0ab26540fe5', // request.py
  'bd5a4ebe47536b16c88975d0d10e71cb5e8fa1347b17d13e0c488ef6a07e606d', // shapes.py
  '0fa36c0902798e3d82a176be7673cb4ebc512b08679cacfcc4b1178b7af4e874', // snapshot.py
  '0982038accbf2ce88956f71439b29a4cb186353560e9ddf80f9a11cc5b3b4045', // validation.py
  'db242d97ae18b86f74925c882f10c8a7bd43987a858ab5f29d1dbabf677dd550', // checker
  '44276088c9ae49fe8cedb55b3eb00afe281445f39c3f32cfc5a28e0f230aad06', // semantic test
  '5a715f770468a48407d30b48d0f8728e26942cd63aa33052459128c3eae8134c', // adversarial test
  '97e295b7a27036041e858ffbfbaae5189100057d9e4751cdb60dff7e12af8535', // ADR-0139
  'f074dde039507ec767df2b79f08029740d4844151d25750e2aabe525e78f2053', // candidate
  '6b79ab6b4b3cbb1a49c1c69fc40988fa67bebda9c4623ddf2af58b60fa98033a', // governance test
]);

function sha256(bytes) {
  return createHash('sha256').update(bytes).digest('hex');
}

function assertOwnership(target) {
  const expected = PLANNING_OWNER_GRAPH_EXPECTED_FILES;
  const dependencies = PLANNING_OWNER_GRAPH_PRIOR_DEPENDENCY_FILES;
  assert.equal(SOURCE_SHA256.length, 24);
  assert.equal(expected.length, 24, 'planning owner graph must own exact24');
  assert.equal(dependencies.length, 53, 'prerequisites must retain exact53');
  assert.equal(new Set([...expected, ...dependencies]).size, 77,
    'exact24 and prior exact53 must be unique and disjoint');
  const state = JSON.parse(readFileNoFollow(
    join(target, SCAFFOLD_STATE_FILE), SCAFFOLD_STATE_FILE, 'utf8'));
  assert.equal(state.version, 1);
  const ledger = new Set(state.copied);
  assert.equal(ledger.size, state.copied.length, 'ledger claims must be unique');
  for (const relative of [...expected, ...dependencies]) {
    assert.equal(COPIED_FILES.filter((entry) => entry === relative).length, 1,
      'expected exactly one owner: ' + relative);
    assert.equal(ledger.has(relative), true, 'ledger entry missing: ' + relative);
  }
}

function assertPackage(root, label) {
  const pkg = join(root, PLANNING_OWNER_GRAPH_PACKAGE);
  assertNoSymlinkComponents(pkg, label + ' planning owner graph package');
  assert.equal(lstatSync(pkg).isDirectory(), true, label + ' package must be a directory');
  assert.deepEqual(readdirSync(pkg).sort(), [...PLANNING_OWNER_GRAPH_PACKAGE_NAMES].sort(),
    label + ' planning owner graph package must have exact fifteen-file closure');
}

function assertCopy(target, relative, digest) {
  const source = join(SOURCE_ROOT, relative);
  const destination = join(target, relative);
  const sourceInfo = assertSafeRegularFile(source, 'source ' + relative);
  const destinationInfo = assertSafeRegularFile(destination, 'target ' + relative);
  if (digest !== undefined) assert.equal(sourceInfo.mode & 0o777, 0o644,
    'source must use 0644: ' + relative);
  assert.equal(destinationInfo.mode & 0o777, sourceInfo.mode & 0o777,
    'target mode must match source: ' + relative);
  const bytes = readFileNoFollow(source, 'source ' + relative);
  if (digest !== undefined) assert.equal(sha256(registryV44PinBytes(relative, bytes)), digest,
    'source physical pin drifted: ' + relative);
  assert.deepEqual(readFileNoFollow(destination, 'target ' + relative), bytes,
    (digest === undefined ? 'prior-owned dependency' : 'exact24 source')
    + ' must be byte-identical: ' + relative);
}

function assertCopies(target) {
  const expected = PLANNING_OWNER_GRAPH_EXPECTED_FILES;
  const dependencies = PLANNING_OWNER_GRAPH_PRIOR_DEPENDENCY_FILES;
  assertSafeSourceProjection(SOURCE_ROOT, [...expected, ...dependencies]);
  assertSafeSourceProjection(target, [...expected, ...dependencies]);
  assertPackage(SOURCE_ROOT, 'source');
  assertPackage(target, 'target');
  expected.forEach((relative, index) => assertCopy(target, relative, SOURCE_SHA256[index]));
  dependencies.forEach((relative) => assertCopy(target, relative));
}

function assertGovernance(target) {
  for (const [root, label] of [[SOURCE_ROOT, 'source'], [target, 'target']]) {
    const raw = readFileNoFollow(join(root, POLICY), label + ' ' + POLICY);
    assert.equal(sha256(raw), REGISTRY_V45_POLICY_SHA256,
      label + ' policy must match frozen Registry v45 pin');
    const policy = raw.toString('utf8');
    assert.match(policy, /^version: 45$/m);
    assert.match(policy, /^    grant_request_set_structural_repository_slice_complete: true$/m);
    const candidate = policy.split('\n' + CANDIDATE_KEY + ':\n');
    assert.equal(candidate.length, 2, 'must register one planning owner graph candidate');
    const block = candidate[1].split(/\n[a-z][a-z_]*:\n/, 1)[0];
    assert.match(block, /^    copies_go_rust_or_runtime_registration: false$/m);
    assert.match(block, /^    retains_exact_fifty_three_prior_owners_without_reownership: true$/m);
    const checker = PLANNING_OWNER_GRAPH_CHECKER.replace(/\\/g, '/');
    assert.equal(block.includes('checker_argv: [python3, ' + checker + ', --golden, .]'), true);
  }
  const detectors = readFileNoFollow(join(target, DETECTORS), DETECTORS, 'utf8');
  const detector = detectors.split('\n  - id: governance.planning_capability_owner_graph_snapshot_v1_candidate\n');
  assert.equal(detector.length, 2, 'must register one operator-owned shadow detector');
  assert.match(detector[1], /^    state: shadow$/m);
  assert.match(detector[1], /^      owner: operator$/m);
  assert.match(detector[1], /^      acceptance_criterion: null$/m);
  assert.match(detector[1], /^      load_bearing: false$/m);
}

export const PLANNING_OWNER_GRAPH_FORBIDDEN_INSTALLS = Object.freeze([
  'forge-core', 'forge-runtime', 'forge',
  ...['planning-capability-owner-graph-snapshot',
    'planning-capability-owner-partial-graph-snapshot-v1'].flatMap((name) => [
    '.agent/skills/' + name + '.md',
    '.agent/routing/' + name + '.yml',
    '.agent/workflows/' + name + '.yml',
    'skills/' + name,
    '.forge/' + name,
  ]),
]);

export function assertNoPlanningOwnerGraphInstall(target) {
  for (const relative of PLANNING_OWNER_GRAPH_FORBIDDEN_INSTALLS) {
    try {
      lstatSync(join(target, relative));
    } catch (error) {
      if (error?.code === 'ENOENT') continue;
      throw error;
    }
    assert.fail('planning owner graph must not install ' + relative);
  }
}

function runPython(target, argv, evidence) {
  const result = spawnSync('python3', argv, {
    cwd: target, encoding: 'utf8', timeout: 600000,
    env: { PATH: process.env.PATH, PYTHONDONTWRITEBYTECODE: '1', PYTHONPATH: 'harness' },
  });
  assert.equal(result.error, undefined, result.error?.message);
  assert.equal(result.signal, null, 'copied Python check must not be signaled');
  assert.equal(result.status, 0, 'copied Python check must pass\n' + result.stdout + result.stderr);
  assert.match(result.stdout + result.stderr, evidence);
}

export function assertPlanningOwnerGraph(target) {
  assertOwnership(target);
  assertCopies(target);
  assertGovernance(target);
  assertNoPlanningOwnerGraphInstall(target);
}

export function assertPlanningOwnerGraphScaffold(target) {
  assertPlanningOwnerGraph(target);
  runPython(target, ['-S', '-B', PLANNING_OWNER_GRAPH_CHECKER, '--golden', '.'],
    /^VALID_PLANNING_CAPABILITY_OWNER_PARTIAL_GRAPH_SNAPSHOT_V1 /m);
  runPython(target, ['-S', '-B', PLANNING_OWNER_GRAPH_SEMANTIC_TEST], /Ran \d+ tests[\s\S]*\bOK\b/);
  runPython(target, ['-S', '-B', PLANNING_OWNER_GRAPH_ADVERSARIAL_TEST], /Ran \d+ tests[\s\S]*\bOK\b/);
  runPython(target, ['-B', PLANNING_OWNER_GRAPH_GOVERNANCE_TEST], /Ran \d+ tests[\s\S]*\bOK\b/);
  runPython(target, ['-B', 'harness/check.py', '.'], /forge-check: PASS/);
}
