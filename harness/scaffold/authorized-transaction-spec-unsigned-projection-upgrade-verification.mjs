import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { lstatSync, readdirSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

import {
  AUTHORIZED_TRANSACTION_SPEC_UNSIGNED_PROJECTION_EXPECTED_FILES,
} from './authorized-transaction-spec-unsigned-projection-copy-fragment.mjs';
import { COPIED_FILES } from './copy-manifest.mjs';
import {
  assertNoSymlinkComponents, assertSafeRegularFile,
  assertSafeSourceProjection, readFileNoFollow,
} from './scaffold-fs.mjs';

import { REGISTRY_V45_POLICY_SHA256 as POLICY_SHA256, registryV44PinBytes } from './transaction-preflight-source/v44-projection.mjs';

export const AUTHORIZED_TRANSACTION_SPEC_UNSIGNED_PROJECTION_LEGACY_FILES =
  AUTHORIZED_TRANSACTION_SPEC_UNSIGNED_PROJECTION_EXPECTED_FILES;

const SOURCE_ROOT = dirname(dirname(dirname(fileURLToPath(import.meta.url))));
const POLICY = join('.agent', 'engineering', 'governance-contracts.yml');
const DETECTORS = join('.agent', 'engineering', 'detectors.yml');
const SCAFFOLD_STATE = join('.agent', 'scaffold-state.json');
const PACKAGE = join('harness', 'authorized_transaction_spec_contract');
const CANDIDATE = join('harness', 'governance_engineering',
  'authorized_transaction_spec_unsigned_projection_candidate.py');
const PACKAGE_FILES = [
  '__init__.py', 'closure.py', 'codec.py', 'constants.py', 'fixture.py',
  'projection.py', 'relations.py', 'shape.py',
];
const CANDIDATE_KEY =
  'authorized_transaction_spec_unsigned_projection_v1_candidate_contract';
const SUCCESS =
  'STRUCTURALLY_VALID_UNSIGNED_AUTHORIZED_TRANSACTION_SPEC_PROJECTION_V1';
const SCOPE_SHA256 =
  '8ba82b638e8031f0d1be2b9ea6d522a4b9cf064a4ed532e1f0d3281f2dfe874c';

export const AUTHORIZED_TRANSACTION_SPEC_PRIOR_DEPENDENCY_FILES = [
  ...[
    '__init__.py', 'assessment.py', 'canonical.py', 'constants.py',
    'contract.py', 'fixture.py', 'record.py', 'shape.py',
  ].map((name) => join('harness', 'approval_record_contract', name)),
  ...[
    '__init__.py', 'assessment.py', 'canonical.py', 'constants.py',
    'contract.py', 'grant.py', 'scope.py', 'shape.py', 'vocabulary.py',
  ].map((name) => join('harness', 'capability_grant_contract', name)),
  ...[
    '__init__.py', 'atoms.py', 'closure.py', 'codec.py', 'constants.py',
    'fixture.py', 'graph.py', 'shape.py', 'transaction.py',
  ].map((name) => join('harness', 'kernel_decision_contract', name)),
  ...[
    '__init__.py', 'closure.py', 'codec.py', 'constants.py', 'fixture.py',
    'graph.py', 'records.py', 'shape.py',
  ].map((name) => join('harness', 'kernel_operational_contract', name)),
];

const SOURCE_SHA256 = new Map([
  [join('docs', 'adr',
    'ADR-0132-unsigned-authorized-transaction-spec-structural-projection-v1.md'),
  '64416d1b1baad7631964b23cbb64efbba682ca5988facda295a04b16e2872308'],
  [join('docs', 'contracts',
    'authorized-transaction-spec-unsigned-projection-v1.schema.json'),
  'aa0bd156e5509e1c5d172bd5e675c86dc4ff087a300dc0a2c03785473399d429'],
  [join('docs', 'contracts', 'fixtures',
    'authorized-transaction-spec-unsigned-projection-v1.json'),
  'c7bf09f50ba8ef07a55dc92d94f794e62ebcda29ca4391e0be81a52a82cfa4e2'],
  ...[
    ['__init__.py', '6213247abe193c018369dad0e73a293bfc5557bf3d24fd929122ba6863827291'],
    ['closure.py', 'f31b339b915043d4e559b08614452aa9b7f1dadc23c510947a4e68b6028b6627'],
    ['codec.py', '1879500379b5e186882146907b6bb76f4a64bca4b52773a150b47c7a5659b325'],
    ['constants.py', '4dd43a0e12ca0f8e9a1b80f6dff44b28ec049ac52a843587c5b087764b882082'],
    ['fixture.py', '9bf377434e65a85bb5e4c5b127fc71e3d3a0bdbcdcfb7f931c8d02c7f9f1503b'],
    ['projection.py', '7c2dc27ebb1b8c650c1d4bf472fcfa5b327e40edcbd7bfe531e91bcac9a6740f'],
    ['relations.py', '74493c60f132bf9076dd14af971d8a872c982e87dd868b00b20db498b6483c94'],
    ['shape.py', '130760f7b44d0c06784d9a2f7109ea0a0e3e8e905cfaad3b4a1d03da27afaa08'],
  ].map(([name, digest]) => [join(PACKAGE, name), digest]),
  [join('harness', 'authorized_transaction_spec_contract_check.py'),
    '989ae8499c7d4dadb3d9250eb1887dc51329c2d6f72ec19cda4e9b98dc7ea816'],
  [join('harness', 'test_authorized_transaction_spec_contract.py'),
    '6c7c75391c4c241a3e608a4568bdeefec01b8029c16bfcd89761212e1224429b'],
  [join('docs', 'adr',
    'ADR-0133-unsigned-authorized-transaction-spec-governance-and-source-distribution.md'),
  '5972d96c15481d5c4257cc122fe4d204148dc176d1d97ae3b06d69b462020fbb'],
  [join('harness', 'governance_engineering',
    'authorized_transaction_spec_unsigned_projection_candidate.py'),
  '39205f32dcf2e40c465c4d9e8745ce04bd2722afd0e602f0dc4dc9a5c6dc46de'],
  [join('harness', 'governance_engineering',
    'test_authorized_transaction_spec_unsigned_projection_candidate.py'),
  '949551973f66f70a1cd4923211365dce9ad2c7664d8335611d956797b5b22b0e'],
]);

export const AUTHORIZED_TRANSACTION_SPEC_CORE_TEST_ARGV = Object.freeze([
  '-S', '-B', 'harness/test_authorized_transaction_spec_contract.py',
]);

function sha256(bytes) {
  return createHash('sha256').update(bytes).digest('hex');
}

function runPython(target, argv) {
  return spawnSync('python3', argv, {
    cwd: target, encoding: 'utf8', timeout: 600000,
    env: {
      PATH: process.env.PATH,
      PYTHONDONTWRITEBYTECODE: '1',
      PYTHONPATH: 'harness',
    },
  });
}

function assertSuccess(result, label) {
  assert.equal(result.error, undefined, `${label}: ${result.error?.message}`);
  assert.equal(result.signal, null, `${label} must not be signaled`);
  assert.equal(result.status, 0,
    `${label} must pass\n${result.stdout}\n${result.stderr}`);
}

function assertLexicallyAbsent(path, label) {
  try {
    lstatSync(path);
  } catch (error) {
    if (error?.code === 'ENOENT' || error?.code === 'ENOTDIR') return;
    throw new Error(`cannot safely inspect forbidden ${label}: ${error.message}`);
  }
  assert.fail(`ATS source-only distribution must not install ${label}`);
}

function candidateBlock(policy, label) {
  const marker = `\n${CANDIDATE_KEY}:\n`;
  const start = policy.indexOf(marker);
  assert.notEqual(start, -1, `${label} must contain ${CANDIDATE_KEY}`);
  const end = policy.indexOf(
    '\nchange_intake_orchestration_portable_validation:', start + marker.length);
  assert.notEqual(end, -1, `${label} candidate must precede Change Intake`);
  return policy.slice(start + 1, end);
}

function assertClosedOwnership(target) {
  const expected = AUTHORIZED_TRANSACTION_SPEC_UNSIGNED_PROJECTION_EXPECTED_FILES;
  assert.equal(expected.length, 16, 'ATS source distribution must remain exact16');
  assert.equal(new Set(expected).size, 16, 'ATS exact16 paths must remain unique');
  assert.deepEqual([...SOURCE_SHA256.keys()], expected,
    'ATS source pin map must cover exact16 in delivery order');
  assert.equal(AUTHORIZED_TRANSACTION_SPEC_PRIOR_DEPENDENCY_FILES.length, 34,
    'ATS prior dependency closure must remain exact34');
  assert.equal(new Set(AUTHORIZED_TRANSACTION_SPEC_PRIOR_DEPENDENCY_FILES).size, 34,
    'ATS prior exact34 dependencies must remain unique');
  assert.deepEqual(expected.filter((relative) =>
    AUTHORIZED_TRANSACTION_SPEC_PRIOR_DEPENDENCY_FILES.includes(relative)), [],
  'ATS exact16 must not re-own any prior exact34 dependency');
  for (const relative of AUTHORIZED_TRANSACTION_SPEC_PRIOR_DEPENDENCY_FILES) {
    assert.equal(COPIED_FILES.filter((entry) => entry === relative).length, 1,
      `prior dependency must retain exactly one existing owner: ${relative}`);
  }
  const state = JSON.parse(readFileNoFollow(
    join(target, SCAFFOLD_STATE), SCAFFOLD_STATE, 'utf8'));
  assert.equal(state.version, 1, 'ATS distribution requires scaffold ledger v1');
  assert.equal(new Set(state.copied).size, state.copied.length,
    'scaffold ledger copied entries must remain unique');
  for (const relative of expected) assert.equal(
    state.copied.includes(relative), true, `ATS ledger entry missing: ${relative}`);
  const expectedSet = new Set(expected);
  const owned = state.copied.filter((relative) => expectedSet.has(relative)
    || relative.includes('authorized-transaction-spec')
    || relative.includes('authorized_transaction_spec')
    || relative.includes('ADR-0132') || relative.includes('ADR-0133'));
  assert.deepEqual(owned.sort(), [...expected].sort(),
    'ATS ledger ownership must contain exact16 and no residue');
}

function assertPackageClosure(root, label) {
  const directory = join(root, PACKAGE);
  assertNoSymlinkComponents(directory, `${label} ATS package`);
  assert.equal(lstatSync(directory).isDirectory(), true,
    `${label} ATS package must be a real directory`);
  assert.deepEqual(readdirSync(directory).sort(), [...PACKAGE_FILES].sort(),
    `${label} ATS package must have exact eight-file closure`);
}

function assertPriorDependencies(target) {
  const dependencies = AUTHORIZED_TRANSACTION_SPEC_PRIOR_DEPENDENCY_FILES;
  assertSafeSourceProjection(SOURCE_ROOT, dependencies);
  const state = JSON.parse(readFileNoFollow(
    join(target, SCAFFOLD_STATE), SCAFFOLD_STATE, 'utf8'));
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
  const expected = AUTHORIZED_TRANSACTION_SPEC_UNSIGNED_PROJECTION_EXPECTED_FILES;
  assertSafeSourceProjection(SOURCE_ROOT, expected);
  assertPackageClosure(SOURCE_ROOT, 'source');
  assertPackageClosure(target, 'target');
  for (const [relative, digest] of SOURCE_SHA256) {
    const source = join(SOURCE_ROOT, relative);
    const destination = join(target, relative);
    const sourceInfo = assertSafeRegularFile(source, `ATS source ${relative}`);
    const targetInfo = assertSafeRegularFile(destination, `ATS target ${relative}`);
    assert.equal(sourceInfo.mode & 0o777, 0o644, `source ${relative} must use 0644`);
    assert.equal(targetInfo.mode & 0o777, 0o644, `target ${relative} must use 0644`);
    const sourceBytes = readFileNoFollow(source, `ATS source ${relative}`);
    assert.equal(sha256(registryV44PinBytes(relative, sourceBytes)), digest,
      `source ${relative} physical SHA drifted`);
    assert.deepEqual(readFileNoFollow(destination, `ATS target ${relative}`),
      sourceBytes, `target ${relative} must be byte-identical to source`);
  }
}

function assertGovernance(target) {
  for (const [root, label] of [[SOURCE_ROOT, 'source'], [target, 'target']]) {
    const bytes = readFileNoFollow(join(root, POLICY), `${label} ${POLICY}`);
    assert.equal(sha256(bytes), POLICY_SHA256,
      `${label} policy must match frozen Registry v45 pin`);
    const policy = bytes.toString('utf8');
    assert.match(policy, /^version: 45$/m);
    const block = candidateBlock(policy, `${label} ${POLICY}`);
    assert.match(block,
      /^    checker_argv: \[python3, harness\/authorized_transaction_spec_contract_check\.py, --golden, \.\]$/m);
    assert.match(block,
      /^    copies_go_rust_or_runtime_registration: false$/m);
    assert.match(block,
      /^    adds_registry_scope_kind_evaluator_producer_projector_or_runtime_profile: false$/m);
  }
  const candidate = readFileNoFollow(
    join(target, CANDIDATE), CANDIDATE, 'utf8');
  assert.match(candidate, new RegExp(`^SCOPE_SHA256 = "${SCOPE_SHA256}"$`, 'm'),
    'ATS governance candidate must freeze the unchanged complete scope digest');
  const detectors = readFileNoFollow(join(target, DETECTORS), DETECTORS, 'utf8');
  const marker =
    '  - id: governance.authorized_transaction_spec_unsigned_projection_v1_candidate\n';
  assert.equal(detectors.split(marker).length - 1, 1,
    'ATS checker-only detector must occur exactly once');
  const start = detectors.indexOf(marker);
  const next = detectors.indexOf('\n  - id:', start + marker.length);
  const block = detectors.slice(start, next === -1 ? detectors.length : next);
  assert.match(block,
    /argv: \[python3, harness\/authorized_transaction_spec_contract_check\.py, --golden, \.\]/);
}

function assertBehavior(target) {
  const core = runPython(target, AUTHORIZED_TRANSACTION_SPEC_CORE_TEST_ARGV);
  assertSuccess(core, 'copied ATS core tests');
  assert.match(core.stderr, /Ran 21 tests/);
  assert.match(core.stderr, /OK \(skipped=1\)/);
  const governance = runPython(target, ['-B',
    'harness/governance_engineering/'
      + 'test_authorized_transaction_spec_unsigned_projection_candidate.py']);
  assertSuccess(governance, 'copied ATS governance tests');
  assert.match(governance.stderr, /Ran 14 tests/);
  assert.match(governance.stderr, /OK \(skipped=2\)/,
    'generated suite must honestly skip absent Catalyst Go and Rust parity');
  const checker = runPython(target, ['-S', '-B',
    'harness/authorized_transaction_spec_contract_check.py', '--golden', '.']);
  assertSuccess(checker, 'copied ATS golden checker');
  assert.match(checker.stdout, new RegExp(`^${SUCCESS}\\n$`));
  const all = runPython(target, ['-B', 'harness/check.py', '.']);
  assertSuccess(all, 'generated project check after ATS exact16');
  assert.match(all.stdout, /forge-check: PASS/);
}

export const AUTHORIZED_TRANSACTION_SPEC_FORBIDDEN_INSTALLS = [
  ['forge-core'], ['forge-runtime'],
  ['.agent', 'skills', 'authorized-transaction-spec.md'],
  ['.agent', 'routing', 'authorized-transaction-spec.yml'],
  ['.agent', 'workflows', 'authorized-transaction-spec.yml'],
  ['.forge', 'authorized-transaction-spec'],
  ['.forge', 'authorization'], ['.forge', 'execution'],
];

export function assertNoAuthorizedTransactionSpecInstall(target) {
  for (const parts of AUTHORIZED_TRANSACTION_SPEC_FORBIDDEN_INSTALLS) {
    assertLexicallyAbsent(join(target, ...parts), parts.join('/'));
  }
  const expected = AUTHORIZED_TRANSACTION_SPEC_UNSIGNED_PROJECTION_EXPECTED_FILES;
  assert.equal(expected.some((relative) => relative.startsWith('forge-core/')
    || relative.startsWith('forge-runtime/')), false,
  'ATS exact16 must never distribute Catalyst Go/Rust parity or lib registration');
}

export function assertAuthorizedTransactionSpecUnsignedProjection(target) {
  assertClosedOwnership(target);
  assertPriorDependencies(target);
  assertExactSourceProjection(target);
  assertGovernance(target);
  assertNoAuthorizedTransactionSpecInstall(target);
}

export function assertAuthorizedTransactionSpecUnsignedProjectionScaffold(target) {
  assertAuthorizedTransactionSpecUnsignedProjection(target);
  assertBehavior(target);
}
