import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { lstatSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

import {
  CHANGE_INTAKE_ORCHESTRATION_EXPECTED_FILES,
  CHANGE_INTAKE_ORCHESTRATION_PACKAGE_FILES,
} from './change-intake-orchestration-copy-fragment.mjs';
import { WORK_INTENT_EXPECTED_FILES } from './work-intent-copy-fragment.mjs';
import {
  assertSafeRegularFile, assertSafeSourceProjection, readFileNoFollow,
} from './scaffold-fs.mjs';

import { REGISTRY_V45_POLICY_SHA256 as POLICY_SHA256, registryV44PinBytes } from './transaction-preflight-source/v44-projection.mjs';

export const CHANGE_INTAKE_ORCHESTRATION_LEGACY_FILES =
  CHANGE_INTAKE_ORCHESTRATION_EXPECTED_FILES;

const SOURCE_ROOT = dirname(dirname(dirname(fileURLToPath(import.meta.url))));
const PACKAGE_ROOT = join('skills', 'change-intake-orchestration');
const MANIFEST = join(PACKAGE_ROOT, 'references', 'package-manifest.json');
const ADAPTER = join('.agent', 'skills', 'change-intake-orchestration.md');
const ADR_0077 = join('docs', 'adr',
  'ADR-0077-authority-neutral-work-intent-v1-contract.md');
const ADR_0078 = join('docs', 'adr',
  'ADR-0078-work-intent-v1-proposed-candidate-governance-and-source-distribution.md');
const ADR_0131 = join('docs', 'adr',
  'ADR-0131-portable-change-intake-work-intent-validation-skill.md');
const SCHEMA = join('docs', 'contracts', 'work-intent-v1.schema.json');
const GOLDEN = join('docs', 'contracts', 'fixtures', 'work-intent-v1.json');
const PACKAGED_SCHEMA = join(PACKAGE_ROOT, 'references', 'work-intent-v1.schema.json');
const PACKAGED_GOLDEN = join(
  PACKAGE_ROOT, 'references', 'fixtures', 'work-intent-v1.json',
);
const POLICY = join('.agent', 'engineering', 'governance-contracts.yml');
const SCAFFOLD_STATE = join('.agent', 'scaffold-state.json');
const DELIVERY_FILES = [
  ...CHANGE_INTAKE_ORCHESTRATION_EXPECTED_FILES,
  ADAPTER,
];
const SUCCESS = 'STRUCTURALLY_VALID_DECLARED_WORK_INTENT_V1 '
  + '(exact caller-supplied declaration only; no origin authentication, '
  + 'reference resolution, G0, routing, Run or RunJournal existence, lifecycle, '
  + 'approval, authentication, authority, completion, effect, execution, '
  + 'freshness, materiality, ownership, permission, persistence, scope, or truth '
  + 'attestation)';

// Filled only from frozen physical source bytes. The closed-key assertion below
// makes an omitted delivery pin fail before any behavioral claim can pass.
const SOURCE_SHA256 = new Map([
  [ADR_0131, '40c8352e66421356c124a9387aa36f47bc6bb7c62dbc886b46e0c52ed6f0c063'],
  [join('harness', 'governance_engineering',
    'change_intake_orchestration_portable.py'),
  '02335c938f119a9a45a0a11631b826f9007fb61fb136ddc0a13569daa3c21cea'],
  [join('harness', 'governance_engineering',
    'test_change_intake_orchestration_portable.py'),
  '1978c313c1fa710b575c753aaf69d04ff57e9a82ba1881cbdd19679f2dff4a9e'],
  [join(PACKAGE_ROOT, 'SKILL.md'),
    '3b2817639ae251212124bd4bc079bc86525f0d38c774c290a33b852fd010c746'],
  [join(PACKAGE_ROOT, 'agents', 'openai.yaml'),
    'dd831da0850bee0e295683fcd619d7a09b961a312a181f91e814bd894138e8ee'],
  [join(PACKAGE_ROOT, 'references', 'contract.md'),
    '73cbe666f3740bae68e4493a52034886c21e9330f20da750549712e3b84038da'],
  [join(PACKAGE_ROOT, 'references', 'evals.json'),
    '537c5323de6cf7ef7985f4bc23266513d77897be8b8c881721d452323725d166'],
  [PACKAGED_GOLDEN, '8e80553677ebf9f6548a15be4c3cb4ccc8aa6825010a20f2e890e91d1cd7ed7b'],
  [PACKAGED_SCHEMA, '3b02fab59eae8767c86caaa73d0830adcbd92825045b7f27db0c3eca5ee10e01'],
  [MANIFEST, '47bfd5f5f34c53965fc6ca45750fe911cb8dae8a7d537d5aea6901e9833ce452'],
  [join(PACKAGE_ROOT, 'scripts', '_vendor', '__init__.py'),
    '012d42fbd11786d8f23d31d218c3ddb02462da5914c0c3e7c74b300c71847606'],
  ...[
    ['__init__.py', 'a7a4d4ea10307914883433ccca808a2b5fcd784512f04ad4226481f602ac0a61'],
    ['codec.py', '41bdcc5a99d07d01bdbe4b8aac0134a7ca1328bb499bd41563808b895e81b5ed'],
    ['constants.py', '9d4f0ef59226c34a94b31e0f51b4a02b7808af4c05a4c51aa47db32ce1c863fe'],
    ['fixture.py', '94fb552169625d4cb3ca39dae494cf93ca0b22a29cfa0f5db61beafe2df5efea'],
    ['record.py', 'ec7c336b81abd3dd5f8a9508b507b43dafb83cddffa461fa9c9d4c9d7b063127'],
    ['shape.py', 'ab76b3efb9de2dd40f842e84a5ed0cec1d9f47f1f3e4795ae57ad83e34544661'],
  ].map(([name, digest]) => [join(PACKAGE_ROOT, 'scripts', '_vendor',
    'work_intent_contract', name), digest]),
  [join(PACKAGE_ROOT, 'scripts', 'check_package.py'),
    '9b9932bf749cfe9916af60437c4a24721197532e6f478c1e43a6fd4b0c5bb3f3'],
  [join(PACKAGE_ROOT, 'scripts', 'validate_declared_work_intent.py'),
    'da5489c8476eca359b2a95b20c9cd1a2f3b76f3e2b616ad9ed9081bd2247545f'],
  [join(PACKAGE_ROOT, 'tests', 'test_package_integrity.py'),
    '228b07744ca98f92896c6146fd7e6ae2a0304ffdf73431fda9fd7a10a7af4578'],
  [join(PACKAGE_ROOT, 'tests', 'test_portable_adapter.py'),
    '97dc5d94be1003a7456d4745803d15c403dd47d07f05077fd535f5bc4c1780f0'],
  [ADAPTER, 'b254d18a3aa8095da774376746cf6678b468ed22a9f02cdf13f683d95cb6f183'],
]);
const AUTHORITY_SHA256 = new Map([
  [ADR_0077, 'f7bfbe26a4786c42c6d89666d42353fd26414097f2158e223c26f842457b06d5'],
  [ADR_0078, 'af03daac138bab353ae81827317e76df241807f87eb5b32fcdd1de8bd535f363'],
  [SCHEMA, '3b02fab59eae8767c86caaa73d0830adcbd92825045b7f27db0c3eca5ee10e01'],
  [GOLDEN, '8e80553677ebf9f6548a15be4c3cb4ccc8aa6825010a20f2e890e91d1cd7ed7b'],
  [MANIFEST, '47bfd5f5f34c53965fc6ca45750fe911cb8dae8a7d537d5aea6901e9833ce452'],
  [ADR_0131, '40c8352e66421356c124a9387aa36f47bc6bb7c62dbc886b46e0c52ed6f0c063'],
  [ADAPTER, 'b254d18a3aa8095da774376746cf6678b468ed22a9f02cdf13f683d95cb6f183'],
  [POLICY, POLICY_SHA256],
]);

function expectedMode(relative) {
  return relative === join(PACKAGE_ROOT, 'scripts', 'check_package.py')
    || relative === join(PACKAGE_ROOT, 'scripts', 'validate_declared_work_intent.py')
    ? 0o755 : 0o644;
}

function sha256(bytes) {
  return createHash('sha256').update(bytes).digest('hex');
}

function runPython(target, argv, input) {
  return spawnSync('python3', argv, {
    cwd: target, encoding: 'utf8', timeout: 600000,
    env: {
      PATH: process.env.PATH,
      PYTHONDONTWRITEBYTECODE: '1',
      PYTHONPATH: 'harness',
    },
    ...(input === undefined ? {} : { input }),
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
  assert.fail(`Change Intake source-only distribution must not install ${label}`);
}

function assertClosedOwnership(target) {
  assert.equal(CHANGE_INTAKE_ORCHESTRATION_PACKAGE_FILES.length, 18,
    'Change Intake package must remain exact18');
  assert.equal(CHANGE_INTAKE_ORCHESTRATION_EXPECTED_FILES.length, 21,
    'Change Intake fragment must remain exact21');
  assert.equal(new Set(DELIVERY_FILES).size, 22,
    'Change Intake delivery must remain unique exact22 including its adapter');
  assert.deepEqual(CHANGE_INTAKE_ORCHESTRATION_EXPECTED_FILES.filter(
    (relative) => WORK_INTENT_EXPECTED_FILES.includes(relative) || relative === ADAPTER,
  ), [], 'portable fragment must not duplicate universal WorkIntent or adapter ownership');

  const manifest = JSON.parse(readFileNoFollow(
    join(target, MANIFEST), MANIFEST, 'utf8'));
  const declared = manifest.files.map(({ path }) => join(PACKAGE_ROOT, path));
  declared.push(MANIFEST);
  assert.deepEqual([...declared].sort(),
    [...CHANGE_INTAKE_ORCHESTRATION_PACKAGE_FILES].sort(),
    'portable package fragment must equal the closed exact18 manifest');

  const state = JSON.parse(readFileNoFollow(
    join(target, SCAFFOLD_STATE), SCAFFOLD_STATE, 'utf8'));
  assert.equal(state.version, 1, 'Change Intake requires scaffold ledger v1');
  assert.equal(new Set(state.copied).size, state.copied.length,
    'scaffold ledger copied entries must remain unique');
  for (const relative of DELIVERY_FILES) assert.equal(
    state.copied.includes(relative), true,
    `Change Intake ledger entry missing: ${relative}`,
  );
  const expected = new Set(DELIVERY_FILES);
  const owned = state.copied.filter((relative) => (
    relative.includes('change-intake-orchestration')
    || relative.includes('change_intake_orchestration')
    || relative.includes('ADR-0131')
  ));
  assert.deepEqual(owned.sort(), [...expected].sort(),
    'Change Intake ledger ownership must contain exact22 and no residue');
}

function assertExactSourceProjection(target) {
  assert.deepEqual([...SOURCE_SHA256.keys()], DELIVERY_FILES,
    'Change Intake physical pin map must cover exact22 in delivery order');
  assertSafeSourceProjection(SOURCE_ROOT, DELIVERY_FILES);
  for (const relative of DELIVERY_FILES) {
    const source = join(SOURCE_ROOT, relative);
    const destination = join(target, relative);
    const sourceInfo = assertSafeRegularFile(source, `Change Intake source ${relative}`);
    const targetInfo = assertSafeRegularFile(destination, `Change Intake target ${relative}`);
    const mode = expectedMode(relative);
    assert.equal(sourceInfo.mode & 0o777, mode,
      `source ${relative} must use 0${mode.toString(8)}`);
    assert.equal(targetInfo.mode & 0o777, mode,
      `target ${relative} must use 0${mode.toString(8)}`);
    const sourceBytes = readFileNoFollow(source, `Change Intake source ${relative}`);
    assert.equal(sha256(registryV44PinBytes(relative, sourceBytes)), SOURCE_SHA256.get(relative),
      `source ${relative} physical SHA drifted`);
    assert.deepEqual(
      readFileNoFollow(destination, `Change Intake target ${relative}`), sourceBytes,
      `target ${relative} must be byte-identical to source`,
    );
  }
  for (const [relative, expected] of AUTHORITY_SHA256) assert.equal(
    sha256(readFileNoFollow(join(target, relative), relative)), expected,
    `${relative} authority pin drifted`,
  );
  assert.deepEqual(readFileNoFollow(join(target, PACKAGED_SCHEMA), PACKAGED_SCHEMA),
    readFileNoFollow(join(target, SCHEMA), SCHEMA),
  `${PACKAGED_SCHEMA} must be byte-identical to the canonical Schema`);
  assert.deepEqual(readFileNoFollow(join(target, PACKAGED_GOLDEN), PACKAGED_GOLDEN),
    readFileNoFollow(join(target, GOLDEN), GOLDEN),
  `${PACKAGED_GOLDEN} must be byte-identical to the canonical golden`);
}

function assertPackageAndGovernance(target) {
  const checks = [
    ['package checker', ['-I', '-B',
      'skills/change-intake-orchestration/scripts/check_package.py']],
    ['package integrity tests', ['-I', '-B',
      'skills/change-intake-orchestration/tests/test_package_integrity.py']],
    ['portable adapter tests', ['-I', '-B',
      'skills/change-intake-orchestration/tests/test_portable_adapter.py']],
    ['copied governance tests', ['-B', '-m', 'unittest', '-q',
      'harness.governance_engineering.test_change_intake_orchestration_portable']],
  ];
  for (const [label, argv] of checks) assertSuccess(runPython(target, argv), label);
}

function assertGoldenValidator(target) {
  const script = 'skills/change-intake-orchestration/scripts/'
    + 'validate_declared_work_intent.py';
  const input = readFileNoFollow(join(target, GOLDEN), GOLDEN);
  assert.equal(input.at(-1), 0x0a,
    'WorkIntent physical golden must have exactly one framing LF');
  assert.equal(input.subarray(0, -1).includes(0x0a), false,
    'WorkIntent semantic golden bytes must contain no embedded LF');
  const result = runPython(target, ['-I', '-B', script], input.subarray(0, -1));
  assertSuccess(result, 'Change Intake exact-golden explicit-EOF validator');
  assert.equal(result.stdout, `${SUCCESS}\n`);
  assert.equal(result.stderr, '');
}

function assertRegistry(target) {
  const bytes = readFileNoFollow(join(target, POLICY), POLICY);
  assert.equal(sha256(bytes), AUTHORITY_SHA256.get(POLICY),
    `${POLICY} must match the frozen Registry v45 pin`);
  const policy = bytes.toString('utf8');
  assert.match(policy, /^version: 45$/m);
  assert.match(policy, /^change_intake_orchestration_portable_validation:$/m);
  assert.match(policy, /^  semantic_authority: ADR-0077_only$/m);
  assert.match(policy, /^    g0_closure: false$/m);
  assert.match(policy,
    /^    truth_completion_execution_persistence_or_effect: false$/m);
  assert.match(policy,
    /^    adds_kind_evaluator_producer_runtime_profile_or_route: false$/m);
}

export const CHANGE_INTAKE_ORCHESTRATION_FORBIDDEN_INSTALLS = [
  ['forge-core'], ['forge-runtime'], ['forge-kernel'], ['forge'],
  ['skills', 'work-intent'], ['skills', 'work-intent-v1'],
  ['.codex', 'skills', 'change-intake-orchestration'],
  ['.agent', 'routing', 'change-intake-orchestration.yml'],
  ['.agent', 'workflows', 'change-intake-orchestration.yml'],
  ['harness', 'work_intent_adapter'], ['harness', 'work_intent_runtime'],
  ...[
    'change-intake', 'change-intake-orchestration', 'work-intent', 'work-intents',
    'g0', 'run', 'run-journal', 'route', 'runtime', 'state', 'authority',
    'permission', 'approval', 'grant', 'persistence', 'execution', 'effect',
    'producer', 'evaluator', 'consumer',
  ].map((name) => ['.forge', name]),
];

export function assertNoChangeIntakeOrchestrationInstall(target) {
  for (const parts of CHANGE_INTAKE_ORCHESTRATION_FORBIDDEN_INSTALLS) {
    assertLexicallyAbsent(join(target, ...parts), parts.join('/'));
  }
  assertLexicallyAbsent(join(target, 'forge-core', 'internal', 'workintentcontract'),
    'forge-core/internal/workintentcontract');
  assertLexicallyAbsent(join(target, 'forge-runtime', 'crates', 'domain', 'src',
    'work_intent_contract'),
  'forge-runtime/crates/domain/src/work_intent_contract');
  assert.equal(DELIVERY_FILES.some((relative) => relative.startsWith('forge-core/')
    || relative.startsWith('forge-runtime/')), false,
  'Change Intake exact22 must never distribute Catalyst Go/Rust parity');
  assertRegistry(target);
}

export function assertChangeIntakeOrchestrationProjection(target) {
  assertClosedOwnership(target);
  assertExactSourceProjection(target);
  assertRegistry(target);
}

export function assertChangeIntakeOrchestrationScaffold(target) {
  assertChangeIntakeOrchestrationProjection(target);
  assertPackageAndGovernance(target);
  assertGoldenValidator(target);
  assertNoChangeIntakeOrchestrationInstall(target);
  const check = runPython(target, ['-B', 'harness/check.py', '.']);
  assertSuccess(check, 'generated project check after Change Intake exact22');
  assert.match(check.stdout, /forge-check: PASS/);
}
