// Coverage-lock crash recovery: a probe killed mid-transaction must not poison
// every later acceptance run, and must never silently "restore" the wrong tree.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import {
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  readlinkSync,
  rmSync,
  symlinkSync,
  writeFileSync,
} from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import test from 'node:test';

import { probeCoverage } from './acceptance.mjs';
import { COVERAGE_LOCK_FILE } from './acceptance/coverage-lock.mjs';

const LOCK = COVERAGE_LOCK_FILE;
const API_V2 = 'forgeos.coverage-artifact-transaction-lock/v2';
const API_V1 = 'forgeos.coverage-artifact-transaction-lock/v1';

function inPythonRepo(run) {
  const root = mkdtempSync(join(tmpdir(), 'forge-coverage-lock-'));
  try {
    writeFileSync(join(root, 'main.py'), 'VALUE = 1\n');
    writeFileSync(join(root, '.coverage'), 'USER');
    run(root);
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
}

// The stub records whether the real coverage command was reached, so recovery
// tests prove both halves: the lock cleared AND the probe actually proceeded.
function stubExec(root) {
  const state = { ran: false };
  const exec = (_cmd, args) => {
    if (args[0] === '--version') return { ok: true, code: 0, out: 'pytest 9' };
    state.ran = true;
    writeFileSync(join(root, 'coverage.json'), '{"totals":{"percent_covered":100}}');
    return { ok: true, code: 0, out: 'TOTAL 10 0 100%' };
  };
  return { state, exec };
}

function deadPid() {
  const child = spawn(process.execPath, ['-e', '']);
  const pid = child.pid;
  return new Promise((resolve) => child.once('close', () => resolve(pid)));
}

test('a lock whose owner is dead is recovered automatically', async () => {
  const pid = await deadPid();
  inPythonRepo((root) => {
    writeFileSync(join(root, LOCK), JSON.stringify({
      api_version: API_V2,
      created_at_unix_ms: Date.now(),
      pid,
      pid_ns: readlinkSync('/proc/self/ns/pid'),
      start_time: '1',
      token: 'a'.repeat(32),
    }));
    const { state, exec } = stubExec(root);
    const result = probeCoverage(root, exec);
    assert.equal(result.status, 'PASS');
    assert.equal(state.ran, true);
    assert.equal(existsSync(join(root, LOCK)), false);
    assert.equal(readFileSync(join(root, '.coverage'), 'utf8'), 'USER');
  });
});

// The real-world failure: acceptance workers run under `unshare --pid`, so the
// lock records the namespaced pid 2. From the outside that pid may exist (kernel
// thread) or not; either way it says nothing about the owner. An old record is
// therefore recovered, not waited on forever.
test('a legacy or namespaced record older than the wait window is recovered', () => {
  inPythonRepo((root) => {
    writeFileSync(join(root, LOCK), JSON.stringify({
      api_version: API_V1,
      created_at_unix_ms: 0,
      pid: 2,
      token: 'b'.repeat(32),
    }));
    const { state, exec } = stubExec(root);
    assert.equal(probeCoverage(root, exec).status, 'PASS');
    assert.equal(state.ran, true);
    assert.equal(existsSync(join(root, LOCK)), false);
  });
});

// Recovery is refused while a backup directory still holds the user's artifacts:
// only a human can decide which copy is correct.
test('an interrupted artifact transaction blocks recovery and names the paths', async () => {
  const pid = await deadPid();
  inPythonRepo((root) => {
    const backup = join(root, '.forge-coverage-backup-test');
    mkdirSync(backup);
    const moved = join(backup, 'artifact-0');
    writeFileSync(moved, 'USER');
    writeFileSync(join(root, LOCK), JSON.stringify({
      api_version: API_V2,
      created_at_unix_ms: Date.now(),
      pid,
      pid_ns: readlinkSync('/proc/self/ns/pid'),
      start_time: '1',
      token: 'c'.repeat(32),
    }));
    const { state, exec } = stubExec(root);
    assert.throws(() => probeCoverage(root, exec),
      /interrupted coverage artifact transaction.*manual recovery required/s);
    assert.equal(state.ran, false);
    assert.equal(existsSync(join(root, LOCK)), true);
    assert.equal(readFileSync(moved, 'utf8'), 'USER');
  });
});

test('an untrusted lock symlink is never followed or removed', () => {
  inPythonRepo((root) => {
    const outside = join(root, 'outside-lock-target');
    writeFileSync(outside, 'DO NOT TOUCH');
    symlinkSync('outside-lock-target', join(root, LOCK));
    const { state, exec } = stubExec(root);
    assert.throws(() => probeCoverage(root, exec), /unsafe coverage lock path/);
    assert.equal(state.ran, false);
    assert.equal(readFileSync(outside, 'utf8'), 'DO NOT TOUCH');
    assert.equal(readlinkSync(join(root, LOCK)), 'outside-lock-target');
  });
});
