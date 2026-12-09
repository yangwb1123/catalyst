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
  AUTHORIZED_TRANSACTION_SPEC_UNSIGNED_PROJECTION_EXPECTED_FILES,
} from './authorized-transaction-spec-unsigned-projection-copy-fragment.mjs';
import {
  assertAuthorizedTransactionSpecUnsignedProjection,
  assertAuthorizedTransactionSpecUnsignedProjectionScaffold,
  assertNoAuthorizedTransactionSpecInstall,
  AUTHORIZED_TRANSACTION_SPEC_FORBIDDEN_INSTALLS,
  AUTHORIZED_TRANSACTION_SPEC_PRIOR_DEPENDENCY_FILES,
} from './authorized-transaction-spec-unsigned-projection-upgrade-verification.mjs';
import {
  assertRegistryV40Projection, REGISTRY_V41_ADDED_FILES,
  REGISTRY_V41_SHARED_OWNER_FILES, seedRegistryV40Projection,
} from './authorized-transaction-spec-unsigned-projection-v40-projection.mjs';
import {
  REGISTRY_V42_ADDED_FILES, REGISTRY_V42_SHARED_OWNER_FILES,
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
const MUTATION_TARGET = join('harness', 'authorized_transaction_spec_contract',
  'projection.py');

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

test('ATS distribution is exact16 with disjoint prior-owned exact34', () => {
  const files = AUTHORIZED_TRANSACTION_SPEC_UNSIGNED_PROJECTION_EXPECTED_FILES;
  const dependencies = AUTHORIZED_TRANSACTION_SPEC_PRIOR_DEPENDENCY_FILES;
  assert.equal(files.length, 16);
  assert.equal(new Set(files).size, 16);
  assert.equal(dependencies.length, 34);
  assert.equal(new Set(dependencies).size, 34);
  assert.deepEqual(files.filter((relative) => dependencies.includes(relative)), []);
  assert.equal(files.some((relative) => relative.startsWith('forge-core/')), false);
  assert.equal(files.some((relative) => relative.startsWith('forge-runtime/')), false);
});

test('fresh ATS exact16 source-only scaffold passes behavioral evidence', (t) => {
  const target = initializedProject(t, 'ats-fresh-');
  assert.doesNotThrow(() =>
    assertAuthorizedTransactionSpecUnsignedProjectionScaffold(target));
});

test('ATS bytes, mode, hardlink, symlink, package and ledger fail closed', (t) => {
  const target = initializedProject(t, 'ats-physical-');
  assert.doesNotThrow(() =>
    assertAuthorizedTransactionSpecUnsignedProjection(target));
  const path = join(target, MUTATION_TARGET);
  const original = readFileSync(path);
  writeFileSync(path, Buffer.concat([original, Buffer.from('\n# drift\n')]));
  assert.throws(() => assertAuthorizedTransactionSpecUnsignedProjection(target),
    /byte-identical to source/);
  restoreExact(target, MUTATION_TARGET);
  chmodSync(path, 0o600);
  assert.throws(() => assertAuthorizedTransactionSpecUnsignedProjection(target),
    /0644/);
  chmodSync(path, 0o644);

  const alias = join(target, 'ats-hardlink.py');
  copyFileSync(path, alias);
  rmSync(path);
  linkSync(alias, path);
  assert.throws(() => assertAuthorizedTransactionSpecUnsignedProjection(target),
    /hardlink/);
  rmSync(path);
  rmSync(alias);
  symlinkSync(join(SOURCE_ROOT, MUTATION_TARGET), path);
  assert.throws(() => assertAuthorizedTransactionSpecUnsignedProjection(target),
    /symlink/);
  restoreExact(target, MUTATION_TARGET);

  const copied = state(target).copied;
  writeState(target, copied.filter((relative) => relative !== MUTATION_TARGET));
  assert.throws(() => assertAuthorizedTransactionSpecUnsignedProjection(target),
    /ledger entry missing/);
  writeState(target, copied);
});

test('ATS prior-owned dependency drift and forbidden installs fail closed', (t) => {
  const target = initializedProject(t, 'ats-boundary-');
  const dependency = AUTHORIZED_TRANSACTION_SPEC_PRIOR_DEPENDENCY_FILES[0];
  writeFileSync(join(target, dependency), Buffer.concat([
    readFileSync(join(target, dependency)), Buffer.from('\n# drift\n'),
  ]));
  assert.throws(() => assertAuthorizedTransactionSpecUnsignedProjection(target),
    /prior-owned dependency drifted/);
  restoreExact(target, dependency);
  assert.doesNotThrow(() => assertNoAuthorizedTransactionSpecInstall(target));
  for (const parts of AUTHORIZED_TRANSACTION_SPEC_FORBIDDEN_INSTALLS) {
    const forbidden = join(target, ...parts);
    mkdirSync(forbidden, { recursive: true });
    assert.throws(() => assertNoAuthorizedTransactionSpecInstall(target),
      /must not install/);
    rmSync(forbidden, { recursive: true, force: true });
  }
});

test('real Registry v40 upgrades through v45 and is byte-idempotent', (t) => {
  const target = initializedProject(t, 'ats-v40-');
  seedRegistryV40Projection(target);
  assertRegistryV40Projection(target, SOURCE_ROOT);
  const result = run({
    from: SOURCE_ROOT, target, apply: true, backup: true, prune: false,
  });
  const added = [
    ...REGISTRY_V41_ADDED_FILES, ...REGISTRY_V42_ADDED_FILES,
    ...REGISTRY_V43_ADDED_FILES,
    ...REGISTRY_V44_ADDED_FILES, ...REGISTRY_V45_ADDED_FILES,
  ];
  const changed = [...new Set([
    ...REGISTRY_V41_SHARED_OWNER_FILES, ...REGISTRY_V42_SHARED_OWNER_FILES,
    ...REGISTRY_V43_SHARED_OWNER_FILES,
    ...REGISTRY_V44_SHARED_OWNER_FILES, ...REGISTRY_V45_SHARED_OWNER_FILES,
  ])].filter((relative) => !added.includes(relative));
  assert.deepEqual([...result.drift.added].sort(), [...added].sort());
  assert.deepEqual([...result.drift.changed].sort(), [...changed].sort());
  assert.doesNotThrow(() =>
    assertAuthorizedTransactionSpecUnsignedProjectionScaffold(target));
  const stateBefore = readFileSync(join(target, SCAFFOLD_STATE_FILE));
  const second = run({
    from: SOURCE_ROOT, target, apply: true, backup: false, prune: false,
  });
  assert.deepEqual(second.drift.added, []);
  assert.deepEqual(second.drift.changed, []);
  assert.deepEqual(readFileSync(join(target, SCAFFOLD_STATE_FILE)), stateBefore);
});

test('v43 through v35 inverses retain frozen pins and no later residue', (t) => {
  const target = initializedProject(t, 'ats-historical-');
  const stages = [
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
      ...REGISTRY_V41_ADDED_FILES, ...REGISTRY_V42_ADDED_FILES,
      ...REGISTRY_V43_ADDED_FILES,
      ...REGISTRY_V44_ADDED_FILES, ...REGISTRY_V45_ADDED_FILES,
    ]) {
      assert.equal(existsSync(join(target, relative)), false,
        `historical projection retained v41 path ${relative}`);
      assert.equal(state(target).copied.includes(relative), false,
        `historical ledger retained v41 path ${relative}`);
    }
  }
});

test('v40 collision, unsafe links and mode drift fail closed', (t) => {
  const variants = ['collision', 'mode', 'symlink', 'hardlink'];
  for (const variant of variants) {
    const target = initializedProject(t, `ats-${variant}-`);
    seedRegistryV40Projection(target);
    assertRegistryV40Projection(target, SOURCE_ROOT);
    const relative = REGISTRY_V41_ADDED_FILES[0];
    const path = join(target, relative);
    mkdirSync(dirname(path), { recursive: true });
    if (variant === 'symlink') symlinkSync(join(SOURCE_ROOT, relative), path);
    else if (variant === 'hardlink') {
      const alias = join(target, 'ats-unowned-hardlink-source');
      writeFileSync(alias, readFileSync(join(SOURCE_ROOT, relative)));
      linkSync(alias, path);
    }
    else {
      writeFileSync(path, variant === 'collision'
        ? Buffer.from('user-owned v40 collision\n')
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

test('v40 partial publication failure rolls back every current owned write', (t) => {
  const target = initializedProject(t, 'ats-partial-');
  seedRegistryV40Projection(target);
  assertRegistryV40Projection(target, SOURCE_ROOT);
  const added = [
    ...REGISTRY_V41_ADDED_FILES, ...REGISTRY_V42_ADDED_FILES,
    ...REGISTRY_V43_ADDED_FILES,
    ...REGISTRY_V44_ADDED_FILES, ...REGISTRY_V45_ADDED_FILES,
  ].sort();
  const failAt = added.at(-1);
  const statePath = join(target, SCAFFOLD_STATE_FILE);
  const stateBefore = readFileSync(statePath);
  const changed = [...new Set([
    ...REGISTRY_V41_SHARED_OWNER_FILES, ...REGISTRY_V42_SHARED_OWNER_FILES,
    ...REGISTRY_V43_SHARED_OWNER_FILES,
    ...REGISTRY_V44_SHARED_OWNER_FILES, ...REGISTRY_V45_SHARED_OWNER_FILES,
  ])].filter((relative) => !added.includes(relative));
  const ownersBefore = new Map(changed.map(
    (relative) => [relative, readFileSync(join(target, relative))]));
  assert.throws(() => run(
    { from: SOURCE_ROOT, target, apply: true, backup: false, prune: false },
    new Date('2026-11-19T00:00:00.000Z'),
    { afterAddedReservation({ rel }) {
      if (rel === failAt) throw new Error('forced partial ATS reservation failure');
    } },
  ), /forced partial ATS reservation failure/);
  for (const relative of added) {
    assert.equal(existsSync(join(target, relative)), false,
      `partial upgrade retained added path ${relative}`);
  }
  assert.equal(existsSync(join(target, 'harness',
    'authorized_transaction_spec_contract')), false,
  'partial upgrade retained an ATS package directory');
  assert.deepEqual(readFileSync(statePath), stateBefore);
  for (const [relative, bytes] of ownersBefore) assert.deepEqual(
    readFileSync(join(target, relative)), bytes,
    `partial upgrade retained changed owner ${relative}`);
});
