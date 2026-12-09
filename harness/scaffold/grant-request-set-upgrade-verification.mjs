import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { lstatSync, readdirSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

import { GRANT_REQUEST_SET_EXPECTED_FILES } from './grant-request-set-copy-fragment.mjs';
import {
  PROPOSAL_BOUND_GRANT_REQUEST_EXPECTED_FILES,
} from './proposal-bound-grant-request-copy-fragment.mjs';
import {
  PROPOSAL_BOUND_GRANT_REQUEST_PRIOR_DEPENDENCY_FILES,
} from './proposal-bound-grant-request-upgrade-verification.mjs';
import { COPIED_FILES } from './copy-manifest.mjs';
import {
  assertNoSymlinkComponents, assertSafeRegularFile,
  assertSafeSourceProjection, readFileNoFollow,
} from './scaffold-fs.mjs';

import { REGISTRY_V45_POLICY_SHA256 as POLICY_SHA256, registryV44PinBytes } from './transaction-preflight-source/v44-projection.mjs';

const SOURCE_ROOT = dirname(dirname(dirname(fileURLToPath(import.meta.url))));
const POLICY = join('.agent', 'engineering', 'governance-contracts.yml');
const DETECTORS = join('.agent', 'engineering', 'detectors.yml');
const STATE = join('.agent', 'scaffold-state.json');
const PACKAGE = join('harness', 'grant_request_set_contract');
const CANDIDATE = join('harness', 'governance_engineering',
  'grant_request_set_candidate.py');
const CANDIDATE_KEY = 'grant_request_set_v1_candidate_contract';
const PACKAGE_FILES = [
  '__init__.py', 'codec.py', 'constants.py', 'fixture.py', 'matrix.py',
  'relations.py', 'request_set.py', 'shape.py',
];
const SUCCESS = 'STRUCTURALLY_VALID_GRANT_REQUEST_SET_V1';
const SCOPE_SHA256 =
  '8ba82b638e8031f0d1be2b9ea6d522a4b9cf064a4ed532e1f0d3281f2dfe874c';

export const GRANT_REQUEST_SET_PRIOR_DEPENDENCY_FILES = [
  ...PROPOSAL_BOUND_GRANT_REQUEST_EXPECTED_FILES,
  ...PROPOSAL_BOUND_GRANT_REQUEST_PRIOR_DEPENDENCY_FILES,
];

const SOURCE_SHA256 = new Map([
  [join('docs', 'adr',
    'ADR-0136-grant-request-set-proposal-bound-structural-aggregation-v1.md'),
  'fd185338c4cdff3371f8f079f08b229f5a45d73e5f3bd16bdf0b5e59c73b803a'],
  [join('docs', 'contracts', 'grant-request-set-v1.schema.json'),
    '4974a71a44023fce63446697cc17670e7f3901493ce2728221ac281bce076722'],
  [join('docs', 'contracts', 'fixtures', 'grant-request-set-v1.json'),
    '2e92ba76e78767f1d96ff5ebded40349eea5d08838472791368ce7dfbf256886'],
  ...[
    ['__init__.py', '1512cd87dd82efc132854a3c586340568a86e05e31ce1b00caa007b8c41a701c'],
    ['codec.py', 'b154a15569c790a25cc02b75949914d87a54c4771d373ba5b711261abb699b5d'],
    ['constants.py', 'dbf22ae1819c54b97f0e05d7f527fddb9ab678d1d0862321fb3f30a7f4f7cf44'],
    ['fixture.py', 'cd2289a9b5a3a47815928bdcbab54dc7e604c5fb6ecf7499fda8729a8f67dd0e'],
    ['matrix.py', '3581efc724199813a9be840f9e1db358faa40a0dad4e4abfb90aaf2bb147e036'],
    ['relations.py', '5b480919c41b7535b7d11901076e7d5800a6a566dc22bafcbe3e753bde0a7ed4'],
    ['request_set.py', 'cecdc19cec1fe969b5d0bb317cd0e231fc16493aa9fb70c04cbcd0ba4eac8f19'],
    ['shape.py', 'cdc6b7e21aa5e76b4d0aca36359d48cf9d7cd40e399b901b9240e2a921740782'],
  ].map(([name, digest]) => [join(PACKAGE, name), digest]),
  [join('harness', 'grant_request_set_contract_check.py'),
    '6de1efdbe21dc0bcbeea399eb4705ccd66a6c2e726b9c5bb2cf89d02a6f7f532'],
  [join('harness', 'test_grant_request_set_contract.py'),
    '1ba5a0e3d1265fea745679b5111f5ec91a79f39420b60ffb3984f0f2a125086d'],
  [join('docs', 'adr', 'ADR-0137-grant-request-set-governance-registry-v43.md'),
    'f77dec6be03a544d5c2e16238b9eb5e991ea6de83e1126f4cbb6af21d11243f7'],
  [CANDIDATE, '20db7718dfdfe771c8d79866ff4282c08db08154331265f1b045b33c50e45efb'],
  [join('harness', 'governance_engineering', 'test_grant_request_set_candidate.py'),
    '83c7b423bb3ee98abf8f9022f18f95f7dbd93ad6d5b3a24f2fda448792c35f54'],
]);

function sha256(bytes) {
  return createHash('sha256').update(bytes).digest('hex');
}

function runPython(target, argv) {
  return spawnSync('python3', argv, {
    cwd: target, encoding: 'utf8', timeout: 600000,
    env: { PATH: process.env.PATH, PYTHONDONTWRITEBYTECODE: '1', PYTHONPATH: 'harness' },
  });
}

function assertSuccess(result, label) {
  assert.equal(result.error, undefined, `${label}: ${result.error?.message}`);
  assert.equal(result.signal, null, `${label} must not be signaled`);
  assert.equal(result.status, 0,
    `${label} must pass\n${result.stdout}\n${result.stderr}`);
}

function assertAbsent(path, label) {
  try {
    lstatSync(path);
  } catch (error) {
    if (error?.code === 'ENOENT' || error?.code === 'ENOTDIR') return;
    throw new Error(`cannot safely inspect forbidden ${label}: ${error.message}`);
  }
  assert.fail(`GrantRequestSet distribution must not install ${label}`);
}

function assertClosedOwnership(target) {
  const expected = GRANT_REQUEST_SET_EXPECTED_FILES;
  const dependencies = GRANT_REQUEST_SET_PRIOR_DEPENDENCY_FILES;
  assert.equal(expected.length, 16, 'GrantRequestSet source distribution must be exact16');
  assert.equal(new Set(expected).size, 16, 'GrantRequestSet exact16 paths must be unique');
  assert.deepEqual([...SOURCE_SHA256.keys()], expected,
    'GrantRequestSet source pin map must cover exact16 in delivery order');
  assert.equal(dependencies.length, 66, 'prior dependency closure must be exact66');
  assert.equal(new Set(dependencies).size, 66, 'prior exact66 paths must be unique');
  assert.deepEqual(expected.filter((relative) => dependencies.includes(relative)), []);
  for (const relative of [...expected, ...dependencies]) assert.equal(
    COPIED_FILES.filter((entry) => entry === relative).length, 1,
    `source path must have exactly one owner: ${relative}`);
  const state = JSON.parse(readFileNoFollow(join(target, STATE), STATE, 'utf8'));
  assert.equal(state.version, 1, 'GrantRequestSet distribution requires ledger v1');
  assert.equal(new Set(state.copied).size, state.copied.length,
    'scaffold ledger entries must remain unique');
  for (const relative of expected) assert.equal(state.copied.includes(relative), true,
    `GrantRequestSet ledger entry missing: ${relative}`);
}

function assertPackageClosure(root, label) {
  const directory = join(root, PACKAGE);
  assertNoSymlinkComponents(directory, `${label} GrantRequestSet package`);
  assert.equal(lstatSync(directory).isDirectory(), true,
    `${label} GrantRequestSet package must be a real directory`);
  assert.deepEqual(readdirSync(directory).sort(), [...PACKAGE_FILES].sort(),
    `${label} GrantRequestSet package must have exact eight-file closure`);
}

function assertPriorDependencies(target) {
  const dependencies = GRANT_REQUEST_SET_PRIOR_DEPENDENCY_FILES;
  assertSafeSourceProjection(SOURCE_ROOT, dependencies);
  const state = JSON.parse(readFileNoFollow(join(target, STATE), STATE, 'utf8'));
  for (const relative of dependencies) {
    const source = join(SOURCE_ROOT, relative);
    const destination = join(target, relative);
    const sourceInfo = assertSafeRegularFile(source, `prior source ${relative}`);
    const targetInfo = assertSafeRegularFile(destination, `prior target ${relative}`);
    assert.equal(targetInfo.mode & 0o777, sourceInfo.mode & 0o777,
      `prior dependency mode drifted: ${relative}`);
    assert.deepEqual(readFileNoFollow(destination, `prior target ${relative}`),
      readFileNoFollow(source, `prior source ${relative}`),
      `prior-owned dependency drifted: ${relative}`);
    assert.equal(state.copied.includes(relative), true,
      `prior owner ledger entry missing: ${relative}`);
  }
}

function assertExactSourceProjection(target) {
  const expected = GRANT_REQUEST_SET_EXPECTED_FILES;
  assertSafeSourceProjection(SOURCE_ROOT, expected);
  assertPackageClosure(SOURCE_ROOT, 'source');
  assertPackageClosure(target, 'target');
  for (const [relative, digest] of SOURCE_SHA256) {
    const source = join(SOURCE_ROOT, relative);
    const destination = join(target, relative);
    const sourceInfo = assertSafeRegularFile(source, `source ${relative}`);
    const targetInfo = assertSafeRegularFile(destination, `target ${relative}`);
    assert.equal(sourceInfo.mode & 0o777, 0o644, `source ${relative} must use 0644`);
    assert.equal(targetInfo.mode & 0o777, 0o644, `target ${relative} must use 0644`);
    const sourceBytes = readFileNoFollow(source, `source ${relative}`);
    assert.equal(sha256(registryV44PinBytes(relative, sourceBytes)), digest, `source ${relative} SHA drifted`);
    assert.deepEqual(readFileNoFollow(destination, `target ${relative}`),
      sourceBytes, `target ${relative} must be byte-identical to source`);
  }
}

function candidateBlock(policy, label) {
  const marker = `\n${CANDIDATE_KEY}:\n`;
  const start = policy.indexOf(marker);
  assert.notEqual(start, -1, `${label} must contain ${CANDIDATE_KEY}`);
  const end = policy.indexOf('\nplanning_capability_owner_graph_snapshot_v1_candidate_contract:',
    start + marker.length);
  assert.notEqual(end, -1, `${label} candidate block must be bounded`);
  return policy.slice(start + 1, end);
}

function assertGovernance(target) {
  for (const [root, label] of [[SOURCE_ROOT, 'source'], [target, 'target']]) {
    const bytes = readFileNoFollow(join(root, POLICY), `${label} ${POLICY}`);
    assert.equal(sha256(bytes), POLICY_SHA256,
      `${label} policy must match frozen Registry v45 pin`);
    const policy = bytes.toString('utf8');
    assert.match(policy, /^version: 45$/m);
    const block = candidateBlock(policy, label);
    assert.match(block,
      /^    checker_argv: \[python3, harness\/grant_request_set_contract_check\.py, --golden, \.\]$/m);
    assert.match(block, /^    copies_go_rust_or_runtime_registration: false$/m);
    assert.match(block,
      /^    adds_registry_scope_kind_evaluator_producer_projector_or_runtime_profile: false$/m);
  }
  const candidate = readFileNoFollow(join(target, CANDIDATE), CANDIDATE, 'utf8');
  assert.match(candidate, new RegExp(`^SCOPE_SHA256 = "${SCOPE_SHA256}"$`, 'm'));
  const detectors = readFileNoFollow(join(target, DETECTORS), DETECTORS, 'utf8');
  const marker = '  - id: governance.grant_request_set_v1_candidate\n';
  assert.equal(detectors.split(marker).length - 1, 1,
    'GrantRequestSet checker-only detector must occur exactly once');
  const start = detectors.indexOf(marker);
  const block = detectors.slice(start);
  assert.match(block,
    /argv: \[python3, harness\/grant_request_set_contract_check\.py, --golden, \.\]/);
}

function assertBehavior(target) {
  const core = runPython(target, ['-S', '-B', 'harness/test_grant_request_set_contract.py']);
  assertSuccess(core, 'copied GrantRequestSet core tests');
  assert.match(core.stderr, /Ran 21 tests/);
  assert.match(core.stderr, /OK \(skipped=1\)/);
  const governance = runPython(target,
    ['-B', 'harness/governance_engineering/test_grant_request_set_candidate.py']);
  assertSuccess(governance, 'copied GrantRequestSet governance tests');
  assert.match(governance.stderr, /Ran 15 tests/);
  const checker = runPython(target, ['-S', '-B',
    'harness/grant_request_set_contract_check.py', '--golden', '.']);
  assertSuccess(checker, 'copied GrantRequestSet golden checker');
  assert.match(checker.stdout, new RegExp(`^${SUCCESS}\\n$`));
  const all = runPython(target, ['-B', 'harness/check.py', '.']);
  assertSuccess(all, 'generated project check after GrantRequestSet exact16');
  assert.match(all.stdout, /forge-check: PASS/);
}

export const GRANT_REQUEST_SET_FORBIDDEN_INSTALLS = [
  ['forge-core'], ['forge-runtime'],
  ['.agent', 'skills', 'grant-request-set.md'],
  ['.agent', 'routing', 'grant-request-set.yml'],
  ['.agent', 'workflows', 'grant-request-set.yml'],
  ['.forge', 'grant-request-set'], ['.forge', 'authorization'],
];

export function assertNoGrantRequestSetInstall(target) {
  for (const parts of GRANT_REQUEST_SET_FORBIDDEN_INSTALLS) {
    assertAbsent(join(target, ...parts), parts.join('/'));
  }
  assert.equal(GRANT_REQUEST_SET_EXPECTED_FILES.some((relative) =>
    relative.startsWith('forge-core/') || relative.startsWith('forge-runtime/')),
  false, 'exact16 must never distribute Catalyst Go/Rust parity or registration');
}

export function assertGrantRequestSet(target) {
  assertClosedOwnership(target);
  assertPriorDependencies(target);
  assertExactSourceProjection(target);
  assertGovernance(target);
  assertNoGrantRequestSetInstall(target);
}

export function assertGrantRequestSetScaffold(target) {
  assertGrantRequestSet(target);
  assertBehavior(target);
}
