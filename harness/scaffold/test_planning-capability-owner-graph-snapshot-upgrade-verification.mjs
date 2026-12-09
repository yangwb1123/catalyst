import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import {
  chmodSync, copyFileSync, existsSync, linkSync, mkdirSync, mkdtempSync,
  readFileSync, rmSync, symlinkSync, writeFileSync,
} from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

import {
  PLANNING_OWNER_GRAPH_EXPECTED_FILES, PLANNING_OWNER_GRAPH_PACKAGE,
} from './planning-capability-owner-graph-snapshot-copy-fragment.mjs';
import {
  assertNoPlanningOwnerGraphInstall, assertPlanningOwnerGraph,
  assertPlanningOwnerGraphScaffold, PLANNING_OWNER_GRAPH_FORBIDDEN_INSTALLS,
  PLANNING_OWNER_GRAPH_PRIOR_DEPENDENCY_FILES,
} from './planning-capability-owner-graph-snapshot-upgrade-verification.mjs';
import {
  assertRegistryV43Projection, REGISTRY_V44_ADDED_FILES,
  assertRegistryV44Projection, seedRegistryV44Projection,
  REGISTRY_V44_SHARED_OWNER_FILES, seedRegistryV43Projection,
} from './planning-capability-owner-graph-snapshot-v43-projection.mjs';
import {
  REGISTRY_V45_ADDED_FILES, REGISTRY_V45_SHARED_OWNER_FILES,
} from './transaction-preflight-source/v44-projection.mjs';
import { assertRegistryV42Projection, seedRegistryV42Projection } from './grant-request-set-v42-projection.mjs';
import { assertRegistryV41Projection, seedRegistryV41Projection } from './proposal-bound-grant-request-v41-projection.mjs';
import { assertRegistryV40Projection, seedRegistryV40Projection } from './authorized-transaction-spec-unsigned-projection-v40-projection.mjs';
import { assertRegistryV39Projection, seedRegistryV39Projection } from './change-intake-orchestration-v39-projection.mjs';
import { assertRegistryV38Projection, seedRegistryV38Projection } from './decision-capsule-structural-replay-v38-projection.mjs';
import { assertRegistryV37Projection, seedRegistryV37Projection } from './kernel-decision-reference-v37-projection.mjs';
import { assertRegistryV36Projection, seedRegistryV36Projection } from './kernel-operational-reference-v36-projection.mjs';
import { assertRegistryV35Projection, seedRegistryV35Projection } from './legacy-governance-read-import-v35-projection.mjs';
import { renderScaffoldState, SCAFFOLD_STATE_FILE } from './forge-init.mjs';
import { run } from './forge-upgrade.mjs';

const SOURCE_ROOT = dirname(dirname(dirname(fileURLToPath(import.meta.url))));
const MUTATION_TARGET = join(PLANNING_OWNER_GRAPH_PACKAGE, 'request.py');
const ADDED_AFTER_V43 = [...REGISTRY_V44_ADDED_FILES, ...REGISTRY_V45_ADDED_FILES].sort();
const CHANGED_AFTER_V43 = [...new Set([
  ...REGISTRY_V44_SHARED_OWNER_FILES, ...REGISTRY_V45_SHARED_OWNER_FILES,
])].filter((relative) => !ADDED_AFTER_V43.includes(relative)).sort();

function initializedProject(t) {
  const root = mkdtempSync(join(tmpdir(), 'planning-owner-graph-v44-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const target = join(root, 'project');
  const result = spawnSync(process.execPath, [
    'harness/scaffold/forge-init.mjs', target, '--name', 'owner-graph-scaffold',
  ], { cwd: SOURCE_ROOT, encoding: 'utf8' });
  assert.equal(result.status, 0, result.stdout + '\n' + result.stderr);
  return target;
}

function state(target) {
  return JSON.parse(readFileSync(join(target, SCAFFOLD_STATE_FILE), 'utf8'));
}

function assertNoAdded(target) {
  for (const relative of ADDED_AFTER_V43) {
    assert.equal(existsSync(join(target, relative)), false);
    assert.equal(state(target).copied.includes(relative), false);
  }
  assert.equal(existsSync(join(target, PLANNING_OWNER_GRAPH_PACKAGE)), false);
}

function restoreExact(target, relative) {
  const path = join(target, relative);
  rmSync(path, { force: true });
  copyFileSync(join(SOURCE_ROOT, relative), path);
  chmodSync(path, 0o644);
}

function artifactBytes(target) {
  return new Map([SCAFFOLD_STATE_FILE, ...CHANGED_AFTER_V43].map(
    (relative) => [relative, readFileSync(join(target, relative))]));
}

function assertArtifactBytes(target, expected) {
  for (const [relative, bytes] of expected) {
    assert.deepEqual(readFileSync(join(target, relative)), bytes, relative + ' changed');
  }
}

test('planning owner graph distribution is exact24 and disjoint from prior exact53', () => {
  const added = PLANNING_OWNER_GRAPH_EXPECTED_FILES;
  const prior = PLANNING_OWNER_GRAPH_PRIOR_DEPENDENCY_FILES;
  assert.equal(added.length, 24);
  assert.equal(prior.length, 53);
  assert.equal(new Set([...added, ...prior]).size, 77);
  assert.equal(added.every((path) => /^(docs|harness)[\\/]/.test(path)), true);
});

test('fresh exact24 planning owner graph scaffold passes behavioral evidence', (t) => {
  assertPlanningOwnerGraphScaffold(initializedProject(t));
});

test('exact24 bytes, modes, links, package closure, and ledger fail closed', (t) => {
  const target = initializedProject(t);
  assertPlanningOwnerGraph(target);
  const path = join(target, MUTATION_TARGET);
  writeFileSync(path, '# drift\n');
  assert.throws(() => assertPlanningOwnerGraph(target), /byte-identical/);
  restoreExact(target, MUTATION_TARGET);
  chmodSync(path, 0o600);
  assert.throws(() => assertPlanningOwnerGraph(target), /target mode/);
  restoreExact(target, MUTATION_TARGET);
  const alias = join(target, 'unowned-hardlink.py');
  copyFileSync(path, alias);
  rmSync(path);
  linkSync(alias, path);
  assert.throws(() => assertPlanningOwnerGraph(target), /hardlink/);
  rmSync(path);
  rmSync(alias);
  symlinkSync(join(SOURCE_ROOT, MUTATION_TARGET), path);
  assert.throws(() => assertPlanningOwnerGraph(target), /symlink/);
  restoreExact(target, MUTATION_TARGET);
  const extra = join(dirname(path), 'extra.py');
  writeFileSync(extra, '# unsupported member\n');
  assert.throws(() => assertPlanningOwnerGraph(target), /exact fifteen-file closure/);
  rmSync(extra);
  const copied = state(target).copied.filter((relative) => relative !== MUTATION_TARGET);
  writeFileSync(join(target, SCAFFOLD_STATE_FILE), renderScaffoldState(copied));
  assert.throws(() => assertPlanningOwnerGraph(target), /ledger entry missing/);
});

test('prior dependency drift and non-source installs fail closed', (t) => {
  const target = initializedProject(t);
  const dependency = PLANNING_OWNER_GRAPH_PRIOR_DEPENDENCY_FILES[0];
  writeFileSync(join(target, dependency), '# replaced dependency\n');
  assert.throws(() => assertPlanningOwnerGraph(target), /prior-owned dependency/);
  restoreExact(target, dependency);
  assertNoPlanningOwnerGraphInstall(target);
  for (const relative of PLANNING_OWNER_GRAPH_FORBIDDEN_INSTALLS) {
    const path = join(target, relative);
    mkdirSync(path, { recursive: true });
    assert.throws(() => assertNoPlanningOwnerGraphInstall(target), /must not install/);
    rmSync(path, { recursive: true });
  }
});

test('real v43→v45 includes the frozen v44 delta and writes nothing on repeat', (t) => {
  const target = initializedProject(t);
  seedRegistryV43Projection(target);
  assertRegistryV43Projection(target, SOURCE_ROOT);
  const result = run({ from: SOURCE_ROOT, target, apply: true, backup: true, prune: false });
  assert.deepEqual(result.drift.added, ADDED_AFTER_V43);
  assert.deepEqual(result.drift.changed, CHANGED_AFTER_V43);
  assert.deepEqual(result.removed, []);
  assert.equal(result.written, ADDED_AFTER_V43.length + CHANGED_AFTER_V43.length);
  assertPlanningOwnerGraphScaffold(target);
  const before = artifactBytes(target);
  const second = run({ from: SOURCE_ROOT, target, apply: true, backup: false, prune: false });
  assert.deepEqual(second.drift.added, []);
  assert.deepEqual(second.drift.changed, []);
  assert.equal(second.written, 0);
  assert.equal(second.stateUpdated, false);
  assertArtifactBytes(target, before);
});

test('v45→v44→v43 through v35 inverses preserve frozen pins and eliminate later residue', (t) => {
  const target = initializedProject(t);
  seedRegistryV44Projection(target);
  assertRegistryV44Projection(target, SOURCE_ROOT);
  for (const [seed, verify] of [
    [seedRegistryV43Projection, assertRegistryV43Projection],
    [seedRegistryV42Projection, assertRegistryV42Projection],
    [seedRegistryV41Projection, assertRegistryV41Projection],
    [seedRegistryV40Projection, assertRegistryV40Projection],
    [seedRegistryV39Projection, assertRegistryV39Projection],
    [seedRegistryV38Projection, assertRegistryV38Projection],
    [seedRegistryV37Projection, assertRegistryV37Projection],
    [seedRegistryV36Projection, assertRegistryV36Projection],
    [seedRegistryV35Projection, assertRegistryV35Projection],
  ]) {
    seed(target);
    verify(target, SOURCE_ROOT);
    assertNoAdded(target);
  }
});

for (const variant of ['collision', 'mode', 'symlink', 'hardlink']) {
  test('v43 upgrade refuses ' + variant + ' without changing prior owners', (t) => {
    const target = initializedProject(t);
    seedRegistryV43Projection(target);
    const relative = REGISTRY_V44_ADDED_FILES[0];
    const path = join(target, relative);
    const source = join(SOURCE_ROOT, relative);
    if (variant === 'symlink') symlinkSync(source, path);
    else if (variant === 'hardlink') {
      const alias = join(target, 'unowned-hardlink');
      copyFileSync(source, alias);
      linkSync(alias, path);
    } else if (variant === 'mode') {
      copyFileSync(source, path);
      chmodSync(path, 0o600);
    } else writeFileSync(path, 'unowned collision\n');
    const before = artifactBytes(target);
    assert.throws(() => run({
      from: SOURCE_ROOT, target, apply: true, backup: false, prune: false,
    }), /refusing|unsafe|hardlink|symlink/);
    assertArtifactBytes(target, before);
    assert.equal(existsSync(path), true);
  });
}

test('partial owner graph publication rolls back and leaves v43 and ledger byte-identical', (t) => {
  const target = initializedProject(t);
  seedRegistryV43Projection(target);
  const before = artifactBytes(target);
  const last = [...REGISTRY_V44_ADDED_FILES].sort().at(-1);
  assert.throws(() => run(
    { from: SOURCE_ROOT, target, apply: true, backup: false, prune: false },
    new Date('2026-11-24T00:00:00.000Z'),
    { afterAddedReservation({ rel }) {
      if (rel === last) throw new Error('forced planning owner graph publication failure');
    } },
  ), /forced planning owner graph publication failure/);
  assertNoAdded(target);
  assertArtifactBytes(target, before);
});
