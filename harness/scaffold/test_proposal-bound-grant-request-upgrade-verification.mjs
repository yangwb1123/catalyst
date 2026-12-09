import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import {
  chmodSync, copyFileSync, existsSync, linkSync, lstatSync, mkdirSync,
  mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync,
} from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

import {
  PROPOSAL_BOUND_GRANT_REQUEST_EXPECTED_FILES,
} from './proposal-bound-grant-request-copy-fragment.mjs';
import {
  assertNoProposalBoundGrantRequestInstall, assertProposalBoundGrantRequest,
  assertProposalBoundGrantRequestScaffold,
  PROPOSAL_BOUND_GRANT_REQUEST_FORBIDDEN_INSTALLS,
  PROPOSAL_BOUND_GRANT_REQUEST_PRIOR_DEPENDENCY_FILES,
} from './proposal-bound-grant-request-upgrade-verification.mjs';
import {
  assertRegistryV41Projection, REGISTRY_V42_ADDED_FILES,
  REGISTRY_V42_SHARED_OWNER_FILES, seedRegistryV41Projection,
} from './proposal-bound-grant-request-v41-projection.mjs';
import {
  REGISTRY_V43_ADDED_FILES, REGISTRY_V43_SHARED_OWNER_FILES,
} from './grant-request-set-v42-projection.mjs';
import {
  REGISTRY_V44_ADDED_FILES, REGISTRY_V44_SHARED_OWNER_FILES,
} from './planning-capability-owner-graph-snapshot-v43-projection.mjs';
import {
  REGISTRY_V45_ADDED_FILES, REGISTRY_V45_SHARED_OWNER_FILES,
} from './transaction-preflight-source/v44-projection.mjs';
import {
  assertRegistryV40Projection, seedRegistryV40Projection,
} from './authorized-transaction-spec-unsigned-projection-v40-projection.mjs';
import {
  assertRegistryV39Projection, seedRegistryV39Projection,
} from './change-intake-orchestration-v39-projection.mjs';
import {
  assertRegistryV38Projection, seedRegistryV38Projection,
} from './decision-capsule-structural-replay-v38-projection.mjs';
import {
  assertRegistryV37Projection, seedRegistryV37Projection,
} from './kernel-decision-reference-v37-projection.mjs';
import {
  assertRegistryV36Projection, seedRegistryV36Projection,
} from './kernel-operational-reference-v36-projection.mjs';
import {
  assertRegistryV35Projection, seedRegistryV35Projection,
} from './legacy-governance-read-import-v35-projection.mjs';
import { renderScaffoldState, SCAFFOLD_STATE_FILE } from './forge-init.mjs';
import { run } from './forge-upgrade.mjs';

const SOURCE_ROOT = dirname(dirname(dirname(fileURLToPath(import.meta.url))));
const POLICY = join('.agent', 'engineering', 'governance-contracts.yml');
const MUTATION_TARGET = join('harness',
  'proposal_bound_grant_request_contract', 'request.py');

function initializedProject(t, prefix) {
  const root = mkdtempSync(join(tmpdir(), prefix));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const target = join(root, 'project');
  const result = spawnSync(process.execPath, [
    'harness/scaffold/forge-init.mjs', target, '--name', prefix,
  ], { cwd: SOURCE_ROOT, encoding: 'utf8' });
  assert.equal(result.status, 0, `${result.stdout}\n${result.stderr}`);
  return target;
}

function state(target) {
  return JSON.parse(readFileSync(join(target, SCAFFOLD_STATE_FILE), 'utf8'));
}

function writeState(target, copied) {
  writeFileSync(join(target, SCAFFOLD_STATE_FILE), renderScaffoldState(copied));
}

function restoreExact(target, relative) {
  const path = join(target, relative);
  rmSync(path, { force: true });
  copyFileSync(join(SOURCE_ROOT, relative), path);
  chmodSync(path, lstatSync(join(SOURCE_ROOT, relative)).mode & 0o777);
}

test('proposal-bound distribution is exact16 with disjoint prior exact50', () => {
  const files = PROPOSAL_BOUND_GRANT_REQUEST_EXPECTED_FILES;
  const dependencies = PROPOSAL_BOUND_GRANT_REQUEST_PRIOR_DEPENDENCY_FILES;
  assert.equal(files.length, 16);
  assert.equal(new Set(files).size, 16);
  assert.equal(dependencies.length, 50);
  assert.equal(new Set(dependencies).size, 50);
  assert.deepEqual(files.filter((relative) => dependencies.includes(relative)), []);
  assert.equal(files.some((relative) => relative.startsWith('forge-core/')), false);
  assert.equal(files.some((relative) => relative.startsWith('forge-runtime/')), false);
});

test('fresh proposal-bound exact16 scaffold passes behavioral evidence', (t) => {
  const target = initializedProject(t, 'proposal-bound-fresh-');
  assert.doesNotThrow(() => assertProposalBoundGrantRequestScaffold(target));
});

test('bytes, mode, links, package and ledger fail closed', (t) => {
  const target = initializedProject(t, 'proposal-bound-physical-');
  assert.doesNotThrow(() => assertProposalBoundGrantRequest(target));
  const path = join(target, MUTATION_TARGET);
  const original = readFileSync(path);
  writeFileSync(path, Buffer.concat([original, Buffer.from('\n# drift\n')]));
  assert.throws(() => assertProposalBoundGrantRequest(target), /byte-identical/);
  restoreExact(target, MUTATION_TARGET);
  chmodSync(path, 0o600);
  assert.throws(() => assertProposalBoundGrantRequest(target), /0644/);
  chmodSync(path, 0o644);
  const alias = join(target, 'proposal-bound-hardlink.py');
  copyFileSync(path, alias);
  rmSync(path);
  linkSync(alias, path);
  assert.throws(() => assertProposalBoundGrantRequest(target), /hardlink/);
  rmSync(path);
  rmSync(alias);
  symlinkSync(join(SOURCE_ROOT, MUTATION_TARGET), path);
  assert.throws(() => assertProposalBoundGrantRequest(target), /symlink/);
  restoreExact(target, MUTATION_TARGET);
  const copied = state(target).copied;
  writeState(target, copied.filter((relative) => relative !== MUTATION_TARGET));
  assert.throws(() => assertProposalBoundGrantRequest(target), /ledger entry missing/);
  writeState(target, copied);
});

test('prior dependency drift and forbidden installs fail closed', (t) => {
  const target = initializedProject(t, 'proposal-bound-boundary-');
  const dependency = PROPOSAL_BOUND_GRANT_REQUEST_PRIOR_DEPENDENCY_FILES[0];
  writeFileSync(join(target, dependency), Buffer.concat([
    readFileSync(join(target, dependency)), Buffer.from('\n# drift\n'),
  ]));
  assert.throws(() => assertProposalBoundGrantRequest(target), /prior-owned/);
  restoreExact(target, dependency);
  assert.doesNotThrow(() => assertNoProposalBoundGrantRequestInstall(target));
  for (const parts of PROPOSAL_BOUND_GRANT_REQUEST_FORBIDDEN_INSTALLS) {
    const forbidden = join(target, ...parts);
    mkdirSync(forbidden, { recursive: true });
    assert.throws(() => assertNoProposalBoundGrantRequestInstall(target),
      /must not install/);
    rmSync(forbidden, { recursive: true, force: true });
  }
});

test('real Registry v41 upgrades through v45 and is idempotent', (t) => {
  const target = initializedProject(t, 'proposal-bound-v41-');
  seedRegistryV41Projection(target);
  assertRegistryV41Projection(target, SOURCE_ROOT);
  const result = run({
    from: SOURCE_ROOT, target, apply: true, backup: true, prune: false,
  });
  const added = [...REGISTRY_V42_ADDED_FILES, ...REGISTRY_V43_ADDED_FILES,
    ...REGISTRY_V44_ADDED_FILES, ...REGISTRY_V45_ADDED_FILES].sort();
  assert.deepEqual(result.drift.added, added);
  assert.deepEqual([...result.drift.changed].sort(),
    [...new Set([
      ...REGISTRY_V42_SHARED_OWNER_FILES, ...REGISTRY_V43_SHARED_OWNER_FILES,
      ...REGISTRY_V44_SHARED_OWNER_FILES, ...REGISTRY_V45_SHARED_OWNER_FILES,
    ])].filter((relative) => !added.includes(relative)).sort());
  assert.doesNotThrow(() => assertProposalBoundGrantRequestScaffold(target));
  const stateBefore = readFileSync(join(target, SCAFFOLD_STATE_FILE));
  const second = run({
    from: SOURCE_ROOT, target, apply: true, backup: false, prune: false,
  });
  assert.deepEqual(second.drift.added, []);
  assert.deepEqual(second.drift.changed, []);
  assert.deepEqual(readFileSync(join(target, SCAFFOLD_STATE_FILE)), stateBefore);
});

test('v43 through v35 inverses retain pins and no later residue', (t) => {
  const target = initializedProject(t, 'proposal-bound-historical-');
  seedRegistryV41Projection(target);
  assertRegistryV41Projection(target, SOURCE_ROOT);
  const stages = [
    [seedRegistryV40Projection, assertRegistryV40Projection],
    [seedRegistryV39Projection, assertRegistryV39Projection],
    [seedRegistryV38Projection, assertRegistryV38Projection],
    [seedRegistryV37Projection, assertRegistryV37Projection],
    [seedRegistryV36Projection, assertRegistryV36Projection],
    [seedRegistryV35Projection, assertRegistryV35Projection],
  ];
  for (const [seed, verify] of stages) {
    seed(target);
    verify(target, SOURCE_ROOT);
    for (const relative of [
      ...REGISTRY_V42_ADDED_FILES, ...REGISTRY_V43_ADDED_FILES,
      ...REGISTRY_V44_ADDED_FILES, ...REGISTRY_V45_ADDED_FILES,
    ]) {
      assert.equal(existsSync(join(target, relative)), false);
      assert.equal(state(target).copied.includes(relative), false);
    }
  }
});

test('v41 collision, unsafe links and mode drift fail closed', (t) => {
  for (const variant of ['collision', 'mode', 'symlink', 'hardlink']) {
    const target = initializedProject(t, `proposal-bound-${variant}-`);
    seedRegistryV41Projection(target);
    assertRegistryV41Projection(target, SOURCE_ROOT);
    const relative = REGISTRY_V43_ADDED_FILES[0];
    const path = join(target, relative);
    mkdirSync(dirname(path), { recursive: true });
    if (variant === 'symlink') symlinkSync(join(SOURCE_ROOT, relative), path);
    else if (variant === 'hardlink') {
      const alias = join(target, 'proposal-bound-unowned-hardlink-source');
      writeFileSync(alias, readFileSync(join(SOURCE_ROOT, relative)));
      linkSync(alias, path);
    } else {
      writeFileSync(path, variant === 'collision'
        ? Buffer.from('user-owned v41 collision\n')
        : readFileSync(join(SOURCE_ROOT, relative)));
      if (variant === 'mode') chmodSync(path, 0o600);
    }
    const policyBefore = readFileSync(join(target, POLICY));
    assert.throws(() => run({
      from: SOURCE_ROOT, target, apply: true, backup: false, prune: false,
    }), /refusing|unsafe|hardlink|symlink/);
    assert.deepEqual(readFileSync(join(target, POLICY)), policyBefore);
    assert.equal(state(target).copied.includes(relative), false);
  }
});

test('v41 partial publication failure rolls back every owned write', (t) => {
  const target = initializedProject(t, 'proposal-bound-partial-');
  seedRegistryV41Projection(target);
  assertRegistryV41Projection(target, SOURCE_ROOT);
  const added = [...REGISTRY_V42_ADDED_FILES, ...REGISTRY_V43_ADDED_FILES,
      ...REGISTRY_V44_ADDED_FILES, ...REGISTRY_V45_ADDED_FILES].sort();
  const statePath = join(target, SCAFFOLD_STATE_FILE);
  const stateBefore = readFileSync(statePath);
  const changed = [...new Set([
    ...REGISTRY_V42_SHARED_OWNER_FILES, ...REGISTRY_V43_SHARED_OWNER_FILES,
    ...REGISTRY_V44_SHARED_OWNER_FILES, ...REGISTRY_V45_SHARED_OWNER_FILES,
  ])].filter((relative) => !added.includes(relative));
  const ownersBefore = new Map(changed.map(
    (relative) => [relative, readFileSync(join(target, relative))]));
  assert.throws(() => run(
    { from: SOURCE_ROOT, target, apply: true, backup: false, prune: false },
    new Date('2026-11-19T00:00:00.000Z'),
    { afterAddedReservation({ rel }) {
      if (rel === added.at(-1)) throw new Error('forced proposal-bound failure');
    } },
  ), /forced proposal-bound failure/);
  for (const relative of added) assert.equal(existsSync(join(target, relative)), false);
  assert.equal(existsSync(join(target, 'harness',
    'proposal_bound_grant_request_contract')), false);
  assert.deepEqual(readFileSync(statePath), stateBefore);
  for (const [relative, bytes] of ownersBefore) assert.deepEqual(
    readFileSync(join(target, relative)), bytes);
});
