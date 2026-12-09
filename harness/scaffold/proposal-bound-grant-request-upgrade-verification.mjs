import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { lstatSync, readdirSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

import {
  PROPOSAL_BOUND_GRANT_REQUEST_EXPECTED_FILES,
} from './proposal-bound-grant-request-copy-fragment.mjs';
import {
  AUTHORIZED_TRANSACTION_SPEC_UNSIGNED_PROJECTION_EXPECTED_FILES,
} from './authorized-transaction-spec-unsigned-projection-copy-fragment.mjs';
import {
  AUTHORIZED_TRANSACTION_SPEC_PRIOR_DEPENDENCY_FILES,
} from './authorized-transaction-spec-unsigned-projection-upgrade-verification.mjs';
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
const PACKAGE = join('harness', 'proposal_bound_grant_request_contract');
const CANDIDATE = join('harness', 'governance_engineering',
  'proposal_bound_grant_request_candidate.py');
const CANDIDATE_KEY = 'proposal_bound_grant_request_v1_candidate_contract';
const PACKAGE_FILES = [
  '__init__.py', 'closure.py', 'codec.py', 'constants.py', 'fixture.py',
  'relations.py', 'request.py', 'shape.py',
];
const SUCCESS = 'STRUCTURALLY_VALID_PROPOSAL_BOUND_GRANT_REQUEST_V1';
const SCOPE_SHA256 =
  '8ba82b638e8031f0d1be2b9ea6d522a4b9cf064a4ed532e1f0d3281f2dfe874c';
// Replaced only after the parent freezes the complete active policy.

export const PROPOSAL_BOUND_GRANT_REQUEST_PRIOR_DEPENDENCY_FILES = [
  ...AUTHORIZED_TRANSACTION_SPEC_UNSIGNED_PROJECTION_EXPECTED_FILES,
  ...AUTHORIZED_TRANSACTION_SPEC_PRIOR_DEPENDENCY_FILES,
];

const SOURCE_SHA256 = new Map([
  [join('docs', 'adr',
    'ADR-0134-proposal-bound-grant-request-structural-binding-v1.md'),
  'f38f9ec663c7e26dffcf0e2c2cb6e54d223904baea570552e81ecef6468a9779'],
  [join('docs', 'contracts', 'proposal-bound-grant-request-v1.schema.json'),
    '9b20eb19c96a7eb2024b3d408d216ec13cfcb4cf5546882934891bca87cae449'],
  [join('docs', 'contracts', 'fixtures', 'proposal-bound-grant-request-v1.json'),
    '75c3f28c91ea30d6f988bdc4576dddb3d9a99c42a718f1343fd1075bc8b73074'],
  ...[
    ['__init__.py', '4f931fd421bebb6bb4dbab8b5f7dd88b9463d3fc2faa519de0a5c60c2fdcc9ce'],
    ['closure.py', '4738aab3b66e31b97fe92328ed53acf4d01bcbca1c9d0fd74d91b2ac1b230e26'],
    ['codec.py', '568ae5bd303e723e98b2ebfdb8cabe5c06acf62d39f76897138e9d650684ab23'],
    ['constants.py', '913ae430d73c774158315d99732406ed3b1fecc7789b68af5893c4b11c07da54'],
    ['fixture.py', '39e8efc6cc1546268a50a1a2482028c86b1353866525c8fd28316d1af985b254'],
    ['relations.py', '3589024a60dceda3c3ebd9fd379b6b74af017adf956d9d59a057051fc3559658'],
    ['request.py', 'e412345e246d1fc45fa7e982b153374aedb0f42351c28d576d00c0569dbbf7c9'],
    ['shape.py', '8a7fd50ee1de913daf652bfd165de572c009241eaf11f6e1502a68f7944f894a'],
  ].map(([name, digest]) => [join(PACKAGE, name), digest]),
  [join('harness', 'proposal_bound_grant_request_contract_check.py'),
    '2aaa4ffa0f75881be98bfeaafd01037708026c82ca1d8872637d2a7bccfcae82'],
  [join('harness', 'test_proposal_bound_grant_request_contract.py'),
    '66643f8db29185c20751cc899cc8ced799bab7658e8cd10488f4e47217e01c3a'],
  [join('docs', 'adr',
    'ADR-0135-proposal-bound-grant-request-governance-registry-v42.md'),
  'caecee69750c38bda2f5ad3281eab1db00698d52309bf23512896f5757de67af'],
  [CANDIDATE, 'e8b18c8e7010fba0c90dd0177b224973df20fe2dc2a02c23fbb0897c3107cf5d'],
  [join('harness', 'governance_engineering',
    'test_proposal_bound_grant_request_candidate.py'),
  'a62a76bf574554b7417df6ff6b231f03d5c1536ecbe8a819eff0dc09c6c3a75a'],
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
  assert.fail(`proposal-bound request distribution must not install ${label}`);
}

function assertClosedOwnership(target) {
  const expected = PROPOSAL_BOUND_GRANT_REQUEST_EXPECTED_FILES;
  const dependencies = PROPOSAL_BOUND_GRANT_REQUEST_PRIOR_DEPENDENCY_FILES;
  assert.equal(expected.length, 16, 'proposal-bound source distribution must be exact16');
  assert.equal(new Set(expected).size, 16, 'proposal-bound exact16 paths must be unique');
  assert.deepEqual([...SOURCE_SHA256.keys()], expected,
    'proposal-bound source pin map must cover exact16 in delivery order');
  assert.equal(dependencies.length, 50, 'prior dependency closure must be exact50');
  assert.equal(new Set(dependencies).size, 50, 'prior exact50 paths must be unique');
  assert.deepEqual(expected.filter((relative) => dependencies.includes(relative)), []);
  for (const relative of expected) assert.equal(
    COPIED_FILES.filter((entry) => entry === relative).length, 1,
    `proposal-bound exact16 path must have exactly one owner: ${relative}`);
  for (const relative of dependencies) assert.equal(
    COPIED_FILES.filter((entry) => entry === relative).length, 1,
    `prior dependency must retain exactly one owner: ${relative}`);
  const state = JSON.parse(readFileNoFollow(join(target, STATE), STATE, 'utf8'));
  assert.equal(state.version, 1, 'proposal-bound distribution requires ledger v1');
  assert.equal(new Set(state.copied).size, state.copied.length,
    'scaffold ledger entries must remain unique');
  for (const relative of expected) assert.equal(state.copied.includes(relative), true,
    `proposal-bound ledger entry missing: ${relative}`);
}

function assertPackageClosure(root, label) {
  const directory = join(root, PACKAGE);
  assertNoSymlinkComponents(directory, `${label} proposal-bound package`);
  assert.equal(lstatSync(directory).isDirectory(), true,
    `${label} proposal-bound package must be a real directory`);
  assert.deepEqual(readdirSync(directory).sort(), [...PACKAGE_FILES].sort(),
    `${label} proposal-bound package must have exact eight-file closure`);
}

function assertPriorDependencies(target) {
  const dependencies = PROPOSAL_BOUND_GRANT_REQUEST_PRIOR_DEPENDENCY_FILES;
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
  const expected = PROPOSAL_BOUND_GRANT_REQUEST_EXPECTED_FILES;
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
  const end = policy.indexOf('\nchange_intake_orchestration_portable_validation:',
    start + marker.length);
  assert.notEqual(end, -1, `${label} candidate block must be bounded`);
  return policy.slice(start + 1, end);
}

function assertGovernance(target) {
  assert.match(POLICY_SHA256, /^[0-9a-f]{64}$/,
    'Registry v45 policy SHA must be frozen before verification');
  for (const [root, label] of [[SOURCE_ROOT, 'source'], [target, 'target']]) {
    const bytes = readFileNoFollow(join(root, POLICY), `${label} ${POLICY}`);
    assert.equal(sha256(bytes), POLICY_SHA256,
      `${label} policy must match frozen Registry v45 pin`);
    const policy = bytes.toString('utf8');
    assert.match(policy, /^version: 45$/m);
    const block = candidateBlock(policy, label);
    assert.match(block,
      /^    checker_argv: \[python3, harness\/proposal_bound_grant_request_contract_check\.py, --golden, \.\]$/m);
    assert.match(block, /^    copies_go_rust_or_runtime_registration: false$/m);
    assert.match(block,
      /^    adds_registry_scope_kind_evaluator_producer_projector_or_runtime_profile: false$/m);
  }
  const candidate = readFileNoFollow(join(target, CANDIDATE), CANDIDATE, 'utf8');
  assert.match(candidate, new RegExp(`^SCOPE_SHA256 = "${SCOPE_SHA256}"$`, 'm'));
  const detectors = readFileNoFollow(join(target, DETECTORS), DETECTORS, 'utf8');
  const marker = '  - id: governance.proposal_bound_grant_request_v1_candidate\n';
  assert.equal(detectors.split(marker).length - 1, 1,
    'proposal-bound checker-only detector must occur exactly once');
  const start = detectors.indexOf(marker);
  const next = detectors.indexOf('\n  - id:', start + marker.length);
  const block = detectors.slice(start, next === -1 ? detectors.length : next);
  assert.match(block,
    /argv: \[python3, harness\/proposal_bound_grant_request_contract_check\.py, --golden, \.\]/);
}

function assertBehavior(target) {
  const core = runPython(target,
    ['-S', '-B', 'harness/test_proposal_bound_grant_request_contract.py']);
  assertSuccess(core, 'copied proposal-bound core tests');
  assert.match(core.stderr, /Ran 18 tests/);
  assert.match(core.stderr, /OK \(skipped=1\)/);
  const governance = runPython(target, ['-B',
    'harness/governance_engineering/test_proposal_bound_grant_request_candidate.py']);
  assertSuccess(governance, 'copied proposal-bound governance tests');
  assert.match(governance.stderr, /Ran 19 tests/);
  assert.match(governance.stderr, /OK \(skipped=4\)\s*$/,
    'scaffold has no Catalyst-only Go or Rust parity or source mutation fixtures');
  const checker = runPython(target, ['-S', '-B',
    'harness/proposal_bound_grant_request_contract_check.py', '--golden', '.']);
  assertSuccess(checker, 'copied proposal-bound golden checker');
  assert.match(checker.stdout, new RegExp(`^${SUCCESS}\\n$`));
  const all = runPython(target, ['-B', 'harness/check.py', '.']);
  assertSuccess(all, 'generated project check after proposal-bound exact16');
  assert.match(all.stdout, /forge-check: PASS/);
}

export const PROPOSAL_BOUND_GRANT_REQUEST_FORBIDDEN_INSTALLS = [
  ['forge-core'], ['forge-runtime'],
  ['.agent', 'skills', 'proposal-bound-grant-request.md'],
  ['.agent', 'routing', 'proposal-bound-grant-request.yml'],
  ['.agent', 'workflows', 'proposal-bound-grant-request.yml'],
  ['.forge', 'proposal-bound-grant-request'], ['.forge', 'authorization'],
];

export function assertNoProposalBoundGrantRequestInstall(target) {
  for (const parts of PROPOSAL_BOUND_GRANT_REQUEST_FORBIDDEN_INSTALLS) {
    assertAbsent(join(target, ...parts), parts.join('/'));
  }
  assert.equal(PROPOSAL_BOUND_GRANT_REQUEST_EXPECTED_FILES.some((relative) =>
    relative.startsWith('forge-core/') || relative.startsWith('forge-runtime/')),
  false, 'exact16 must never distribute Catalyst Go/Rust parity or registration');
}

export function assertProposalBoundGrantRequest(target) {
  assertClosedOwnership(target);
  assertPriorDependencies(target);
  assertExactSourceProjection(target);
  assertGovernance(target);
  assertNoProposalBoundGrantRequestInstall(target);
}

export function assertProposalBoundGrantRequestScaffold(target) {
  assertProposalBoundGrantRequest(target);
  assertBehavior(target);
}
