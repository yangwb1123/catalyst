import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import {
  chmodSync, copyFileSync, lstatSync, linkSync, mkdirSync, mkdtempSync,
  readFileSync, readdirSync, rmSync, symlinkSync, writeFileSync,
} from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join, relative } from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

import {
  CHANGE_INTAKE_ORCHESTRATION_EXPECTED_FILES,
  CHANGE_INTAKE_ORCHESTRATION_PACKAGE_FILES,
} from './change-intake-orchestration-copy-fragment.mjs';
import {
  assertChangeIntakeOrchestrationProjection,
  assertChangeIntakeOrchestrationScaffold,
  assertNoChangeIntakeOrchestrationInstall,
  CHANGE_INTAKE_ORCHESTRATION_FORBIDDEN_INSTALLS,
} from './change-intake-orchestration-upgrade-verification.mjs';
import {
  assertRegistryV39Projection, REGISTRY_V40_ADDED_FILES,
  REGISTRY_V40_SHARED_OWNER_FILES, seedRegistryV39Projection,
} from './change-intake-orchestration-v39-projection.mjs';
import {
  REGISTRY_V41_ADDED_FILES, REGISTRY_V41_SHARED_OWNER_FILES,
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
import { SCAFFOLD_STATE_FILE } from './forge-init.mjs';
import { run } from './forge-upgrade.mjs';

const SOURCE_ROOT = dirname(dirname(dirname(fileURLToPath(import.meta.url))));
const ADAPTER = join('.agent', 'skills', 'change-intake-orchestration.md');
const ADR = join('docs', 'adr',
  'ADR-0131-portable-change-intake-work-intent-validation-skill.md');
const PHYSICAL_TARGET = ADAPTER;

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

function snapshotTree(root) {
  const rows = [];
  function walk(directory) {
    for (const entry of readdirSync(directory, { withFileTypes: true })) {
      const path = join(directory, entry.name);
      const rel = relative(root, path);
      const info = lstatSync(path);
      if (entry.isDirectory()) {
        rows.push([rel, 'directory', info.mode & 0o777]);
        walk(path);
      } else if (entry.isFile()) {
        rows.push([rel, 'file', info.mode & 0o777, readFileSync(path)]);
      } else if (entry.isSymbolicLink()) {
        rows.push([rel, 'symlink']);
      } else {
        rows.push([rel, 'special', info.mode]);
      }
    }
  }
  walk(root);
  return rows;
}

function restoreExact(target, relativePath) {
  const path = join(target, relativePath);
  rmSync(path, { force: true });
  copyFileSync(join(SOURCE_ROOT, relativePath), path);
  chmodSync(path, lstatSync(join(SOURCE_ROOT, relativePath)).mode & 0o777);
}

test('Change Intake fragment is closed exact18/exact21/exact22', () => {
  assert.equal(CHANGE_INTAKE_ORCHESTRATION_PACKAGE_FILES.length, 18);
  assert.equal(CHANGE_INTAKE_ORCHESTRATION_EXPECTED_FILES.length, 21);
  assert.equal(REGISTRY_V40_ADDED_FILES.length, 22);
  assert.equal(new Set(REGISTRY_V40_ADDED_FILES).size, 22);
  assert.equal(REGISTRY_V40_ADDED_FILES.includes(ADAPTER), true);
  assert.equal(CHANGE_INTAKE_ORCHESTRATION_EXPECTED_FILES.includes(ADAPTER), false);
});

test('fresh Change Intake source-only scaffold passes physical and behavioral evidence', (t) => {
  const target = initializedProject(t, 'change-intake-fresh-');
  assert.doesNotThrow(() => assertChangeIntakeOrchestrationScaffold(target));
});

test('Change Intake physical bytes, mode, hardlink and symlink fail closed', (t) => {
  const target = initializedProject(t, 'change-intake-physical-');
  assert.doesNotThrow(() => assertChangeIntakeOrchestrationProjection(target));
  const path = join(target, PHYSICAL_TARGET);
  const original = readFileSync(path);
  writeFileSync(path, Buffer.concat([original, Buffer.from('\nphysical drift\n')]));
  assert.throws(() => assertChangeIntakeOrchestrationProjection(target),
    /byte-identical to source|physical SHA drifted/);
  restoreExact(target, PHYSICAL_TARGET);
  chmodSync(path, 0o600);
  assert.throws(() => assertChangeIntakeOrchestrationProjection(target), /0644/);
  chmodSync(path, 0o644);

  const alias = join(target, 'change-intake-adapter-hardlink.md');
  copyFileSync(path, alias);
  rmSync(path);
  linkSync(alias, path);
  assert.throws(() => assertChangeIntakeOrchestrationProjection(target), /hardlink/);
  rmSync(path);
  rmSync(alias);
  symlinkSync(join(SOURCE_ROOT, PHYSICAL_TARGET), path);
  assert.throws(() => assertChangeIntakeOrchestrationProjection(target), /symlink/);
  restoreExact(target, PHYSICAL_TARGET);
});

test('source-only boundary rejects host, runtime, authority and effect installs', (t) => {
  const target = initializedProject(t, 'change-intake-forbidden-');
  assert.doesNotThrow(() => assertNoChangeIntakeOrchestrationInstall(target));
  for (const parts of CHANGE_INTAKE_ORCHESTRATION_FORBIDDEN_INSTALLS) {
    const forbidden = join(target, ...parts);
    mkdirSync(forbidden, { recursive: true });
    assert.throws(() => assertNoChangeIntakeOrchestrationInstall(target),
      /must not install/);
    rmSync(forbidden, { recursive: true, force: true });
  }
  const broken = join(target, '.forge', 'authority');
  mkdirSync(dirname(broken), { recursive: true });
  symlinkSync('missing-authority-target', broken);
  assert.throws(() => assertNoChangeIntakeOrchestrationInstall(target),
    /must not install/);
});

test('real Registry v39 upgrades through v45 then is byte-idempotent', (t) => {
  const target = initializedProject(t, 'change-intake-v39-');
  seedRegistryV39Projection(target);
  assertRegistryV39Projection(target, SOURCE_ROOT);
  const result = run({
    from: SOURCE_ROOT, target, apply: true, backup: true, prune: false,
  });
  const added = [
    ...REGISTRY_V40_ADDED_FILES, ...REGISTRY_V41_ADDED_FILES,
    ...REGISTRY_V42_ADDED_FILES, ...REGISTRY_V43_ADDED_FILES,
    ...REGISTRY_V44_ADDED_FILES, ...REGISTRY_V45_ADDED_FILES,
  ];
  const changed = [...new Set([
    ...REGISTRY_V40_SHARED_OWNER_FILES, ...REGISTRY_V41_SHARED_OWNER_FILES,
    ...REGISTRY_V42_SHARED_OWNER_FILES, ...REGISTRY_V43_SHARED_OWNER_FILES,
    ...REGISTRY_V44_SHARED_OWNER_FILES, ...REGISTRY_V45_SHARED_OWNER_FILES,
  ])].filter((relative) => !added.includes(relative));
  assert.deepEqual([...result.drift.added].sort(), [...added].sort());
  assert.deepEqual([...result.drift.changed].sort(), [...changed].sort());
  assert.doesNotThrow(() => assertChangeIntakeOrchestrationScaffold(target));
  const stateBefore = readFileSync(join(target, SCAFFOLD_STATE_FILE));
  const second = run({
    from: SOURCE_ROOT, target, apply: true, backup: false, prune: false,
  });
  assert.deepEqual(second.drift.added, []);
  assert.deepEqual(second.drift.changed, []);
  assert.deepEqual(readFileSync(join(target, SCAFFOLD_STATE_FILE)), stateBefore);
});

test('v39 unowned package, ADR and adapter collisions fail before every write', (t) => {
  const collisions = [CHANGE_INTAKE_ORCHESTRATION_PACKAGE_FILES[0], ADR, ADAPTER];
  for (const [index, collision] of collisions.entries()) {
    const target = initializedProject(t, `change-intake-collision-${index}-`);
    seedRegistryV39Projection(target);
    assertRegistryV39Projection(target, SOURCE_ROOT);
    mkdirSync(dirname(join(target, collision)), { recursive: true });
    const bytes = index === 2
      ? readFileSync(join(SOURCE_ROOT, collision))
      : Buffer.from(`user-owned Registry v39 collision ${index}\n`);
    writeFileSync(join(target, collision), bytes);
    const before = snapshotTree(target);
    assert.throws(() => run({
      from: SOURCE_ROOT, target, apply: true, backup: false, prune: false,
    }), /refusing to overwrite unowned scaffold path/);
    assert.deepEqual(snapshotTree(target), before,
      `failed upgrade mutated the tree for ${collision}`);
    assert.equal(state(target).copied.includes(collision), false);
  }
});
