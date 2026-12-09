import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { chmodSync, existsSync, linkSync, lstatSync, mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

import { GENERATED_FILES, PROJECT_INSTANCE_FILES, SCAFFOLD_STATE_FILE } from './forge-init.mjs';
import { run } from './forge-upgrade.mjs';
import { REGISTRY_V45_ADDED_SHA256, REGISTRY_V45_OWNER_EDITS } from './transaction-preflight-source/v44-owner-edits.mjs';
import { assertRegistryV44Projection, seedRegistryV44Projection } from './planning-capability-owner-graph-snapshot-v43-projection.mjs';
import {
  REGISTRY_V45_ADDED_FILES, REGISTRY_V45_SHARED_OWNER_FILES,
} from './transaction-preflight-source/v44-projection.mjs';

const SOURCE_ROOT = dirname(dirname(dirname(fileURLToPath(import.meta.url))));
const IDENTITY_FILES = [...GENERATED_FILES, ...PROJECT_INSTANCE_FILES];
const NEVER_COPIED = [
  join('forge-core', 'internal', ['transaction', 'preflight'].join('')),
  join('harness', 'governance_engineering', 'test_transaction_preflight_candidate.py'),
  join('harness', 'governance_engineering', 'test_transaction_preflight_governance.py'),
  join('harness', 'scaffold'),
  join('bin', 'forge'),
  join('.forge', 'trust-roots'),
];

function initializedProject(t) {
  const root = mkdtempSync(join(tmpdir(), 'transaction-preflight-registry-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const target = join(root, 'project');
  const result = spawnSync(process.execPath, [
    'harness/scaffold/forge-init.mjs', target, '--name', 'preflight-source-only',
  ], { cwd: SOURCE_ROOT, encoding: 'utf8' });
  assert.equal(result.status, 0, result.stdout + '\n' + result.stderr);
  return target;
}

function byteSnapshot(root, relativePaths) {
  return relativePaths.map((relative) => readFileSync(join(root, relative)));
}

function assertActiveGovernance(target) {
  const result = spawnSync('python3', ['-B', 'harness/check.py', '.'], { cwd: target, encoding: 'utf8' });
  assert.equal(result.status, 0, result.stdout + '\n' + result.stderr);
  assert.match(result.stdout, /forge-check: PASS/);
}

function assertDistribution(target) {
  const state = JSON.parse(readFileSync(join(target, SCAFFOLD_STATE_FILE), 'utf8'));
  assert.equal(state.version, 1);
  assert.equal(new Set(state.copied).size, state.copied.length);
  for (const relative of [...REGISTRY_V45_ADDED_FILES, ...REGISTRY_V45_SHARED_OWNER_FILES]) {
    const path = join(target, relative);
    const bytes = readFileSync(path);
    const src = join(SOURCE_ROOT, relative);
    const expected = REGISTRY_V45_ADDED_SHA256[relative] ?? REGISTRY_V45_OWNER_EDITS[relative][1];
    assert.equal(createHash('sha256').update(bytes).digest('hex'), expected, relative);
    assert.deepEqual(bytes, readFileSync(src), relative);
    const stat = lstatSync(path);
    assert(stat.isFile() && stat.nlink === 1, relative);
    assert.equal(stat.mode & 0o777, lstatSync(src).mode & 0o777, relative);
    assert(state.copied.includes(relative), 'unclaimed copied path: ' + relative);
  }
  for (const relative of NEVER_COPIED) {
    assert.throws(() => lstatSync(join(target, relative)), { code: 'ENOENT' });
    assert(!state.copied.some((name) => name === relative || name.startsWith(`${relative}/`)), relative);
  }
}

test('fresh v45 copies five unique governance-source files and no runtime or Go-dependent tests', (t) => {
  assert.equal(REGISTRY_V45_ADDED_FILES.length, 5);
  assert.equal(REGISTRY_V45_SHARED_OWNER_FILES.length, 43);
  assert.equal(new Set([...REGISTRY_V45_ADDED_FILES, ...REGISTRY_V45_SHARED_OWNER_FILES]).size,
    5 + REGISTRY_V45_SHARED_OWNER_FILES.length);
  const target = initializedProject(t);
  assertDistribution(target);
  assertActiveGovernance(target);
});

test('real v44→v45 upgrade replaces the exact source delta, preserves identity and is idempotent', (t) => {
  const target = initializedProject(t);
  seedRegistryV44Projection(target);
  assertRegistryV44Projection(target, SOURCE_ROOT);
  const owners = [...REGISTRY_V45_SHARED_OWNER_FILES, SCAFFOLD_STATE_FILE];
  const identity = byteSnapshot(target, IDENTITY_FILES);
  const predecessor = byteSnapshot(target, owners);
  const cfg = { from: SOURCE_ROOT, target, apply: false, backup: true, prune: false };
  const dry = run(cfg);
  assert.deepEqual(dry.drift.added, [...REGISTRY_V45_ADDED_FILES].sort());
  assert.deepEqual(dry.drift.changed, [...REGISTRY_V45_SHARED_OWNER_FILES].sort());
  assert.deepEqual(byteSnapshot(target, owners), predecessor);
  assertRegistryV44Projection(target, SOURCE_ROOT);
  cfg.apply = true;
  const applied = run(cfg);
  assert.deepEqual(applied.drift, dry.drift);
  assert.equal(applied.written, dry.drift.added.length + dry.drift.changed.length);
  assert.equal(applied.backedUp, dry.drift.changed.length);
  assert.deepEqual(byteSnapshot(applied.backupDir, REGISTRY_V45_SHARED_OWNER_FILES), predecessor.slice(0, -1));
  assert.deepEqual(byteSnapshot(target, IDENTITY_FILES), identity);
  assertDistribution(target);
  assertActiveGovernance(target);
  const after = byteSnapshot(target, [...owners, ...REGISTRY_V45_ADDED_FILES]);
  const second = run({ ...cfg, backup: false });
  assert.equal(second.written, 0);
  assert.equal(second.stateUpdated, false);
  assert.deepEqual(byteSnapshot(target, [...owners, ...REGISTRY_V45_ADDED_FILES]), after);
});

for (const variant of ['collision', 'symlink', 'hardlink', 'mode']) {
  test('v44→v45 refuses preexisting v45 ' + variant + ' without writing copied assets', (t) => {
    const target = initializedProject(t);
    seedRegistryV44Projection(target);
    const tracked = [...REGISTRY_V45_SHARED_OWNER_FILES, SCAFFOLD_STATE_FILE, ...IDENTITY_FILES];
    const snapshot = byteSnapshot(target, tracked);
    const relative = REGISTRY_V45_ADDED_FILES[0];
    const path = join(target, relative);
    if (variant === 'symlink') symlinkSync(join(SOURCE_ROOT, relative), path);
    else if (variant === 'hardlink') {
      const alias = join(target, 'identity-fixture');
      writeFileSync(alias, 'unowned identity fixture\n');
      linkSync(alias, path);
    } else {
      writeFileSync(path, variant === 'mode' ? readFileSync(join(SOURCE_ROOT, relative)) : 'unowned fixture\n');
      if (variant === 'mode') chmodSync(path, 0o600);
    }
    assert.throws(() => run({ from: SOURCE_ROOT, target, apply: true, backup: false, prune: false }),
      /refusing|unsafe|hardlink|symlink/);
    assert.deepEqual(byteSnapshot(target, tracked), snapshot);
    assert.equal(existsSync(path), true);
    for (const unused of REGISTRY_V45_ADDED_FILES.slice(1)) assert.equal(existsSync(join(target, unused)), false);
  });
}

test('v45 partial publication restores v44 bytes, ledger, and identity', (t) => {
  const target = initializedProject(t);
  seedRegistryV44Projection(target);
  const tracked = [...REGISTRY_V45_SHARED_OWNER_FILES, SCAFFOLD_STATE_FILE, ...IDENTITY_FILES];
  const snapshot = byteSnapshot(target, tracked);
  assert.throws(() => run({ from: SOURCE_ROOT, target, apply: true, backup: false, prune: false }, new Date(), {
    afterAddedReservation({ rel }) {
      if (rel === [...REGISTRY_V45_ADDED_FILES].sort().at(-1)) throw new Error('injected v45 publication failure');
    },
  }), /injected v45 publication failure/);
  assertRegistryV44Projection(target, SOURCE_ROOT);
  assert.deepEqual(byteSnapshot(target, tracked), snapshot);
});

test('inverse rejects a modified v45 owner without mutating ledger or removing any additions', (t) => {
  const target = initializedProject(t);
  const owner = REGISTRY_V45_SHARED_OWNER_FILES.at(-1);
  const tracked = [...REGISTRY_V45_SHARED_OWNER_FILES, ...REGISTRY_V45_ADDED_FILES, SCAFFOLD_STATE_FILE];
  const path = join(target, owner);
  writeFileSync(path, Buffer.concat([readFileSync(path), Buffer.from('\n# modified\n')]));
  const snapshot = byteSnapshot(target, tracked);
  assert.throws(() => seedRegistryV44Projection(target), /frozen Registry v45 owner bytes drifted/);
  assert.deepEqual(byteSnapshot(target, tracked), snapshot);
});
