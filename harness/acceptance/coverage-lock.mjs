// Exclusive coverage-artifact transaction: one crash-aware lock per repo root.
//
// Coverage commands WRITE report artifacts into the working tree (pytest-cov
// writes .coverage + coverage.json; go writes coverage.out). Two concurrent
// probes would corrupt each other, so a probe moves any existing artifacts into
// a private sibling directory, runs, removes only its own outputs, then restores
// the originals — all under one exclusive lock.
//
// Crash safety: a lock left by a killed probe must NOT be taken over blindly.
// The owner may have died in the middle of the moves with the user's artifacts
// sitting in `.forge-coverage-backup-*`; stealing the lock would let a later
// probe "restore" the wrong tree. So recovery is permitted only when no
// non-empty backup directory exists. Anything else fails closed with the exact
// paths a human must inspect.
//
// Owner liveness is decided by (pid, pid namespace, process start time):
//   * a recycled pid is not mistaken for the original owner (start time differs);
//   * a lock written inside a private PID namespace — acceptance workers run
//     under `unshare --user --pid` and therefore report pid 2 — is not mistaken
//     for "alive" merely because pid 2 exists in the reader's namespace. Such a
//     cross-namespace record is INDETERMINATE: it is waited out, then recovered
//     only under the same no-backup rule.
import {
  closeSync,
  constants as fsConstants,
  existsSync,
  fstatSync,
  fsyncSync,
  linkSync,
  lstatSync,
  mkdtempSync,
  openSync,
  readFileSync,
  readlinkSync,
  readdirSync,
  renameSync,
  rmSync,
  rmdirSync,
  unlinkSync,
  writeFileSync,
} from 'node:fs';
import { randomUUID } from 'node:crypto';
import { join } from 'node:path';

import { assertCoveragePathParents } from '../adapters/coverage-report.mjs';

export const COVERAGE_LOCK_FILE = '.forge-coverage-artifact.lock';
const COVERAGE_LOCK_API = 'forgeos.coverage-artifact-transaction-lock/v2';
const LEGACY_LOCK_API = 'forgeos.coverage-artifact-transaction-lock/v1';
const COVERAGE_LOCK_WAIT_MS = 30_000;
const COVERAGE_LOCK_POLL_MS = 25;
const COVERAGE_LOCK_MAX_BYTES = 1_024;
const COVERAGE_LOCK_FIELDS = new Set([
  'api_version', 'created_at_unix_ms', 'pid', 'pid_ns', 'start_time', 'token',
]);
const LEGACY_LOCK_FIELDS = new Set([
  'api_version', 'created_at_unix_ms', 'pid', 'token',
]);
const BACKUP_PREFIX = '.forge-coverage-backup-';
const coverageLockWaitCell = new Int32Array(new SharedArrayBuffer(4));

// --- owner identity ---------------------------------------------------------

function pidNamespace() {
  try {
    return readlinkSync('/proc/self/ns/pid');
  } catch {
    return 'unknown'; // no procfs (non-Linux): liveness is indeterminate
  }
}

// starttime is field 22 of /proc/<pid>/stat; the comm field may contain spaces
// and parentheses, so parse from the LAST ')'.
function processStartTime(pid) {
  let raw;
  try {
    raw = readFileSync(`/proc/${pid}/stat`, 'utf8');
  } catch {
    return null;
  }
  const tail = raw.slice(raw.lastIndexOf(')') + 1).trim().split(/\s+/);
  return tail[19] ?? null;
}

function ownerState(record) {
  if (typeof record.pid_ns !== 'string' || typeof record.start_time !== 'string') {
    return 'unknown';
  }
  if (record.pid_ns !== pidNamespace()) return 'unknown';
  try {
    process.kill(record.pid, 0);
  } catch (error) {
    if (error?.code === 'ESRCH') return 'dead';
    if (error?.code !== 'EPERM') throw error;
  }
  const current = processStartTime(record.pid);
  return current === record.start_time ? 'alive' : 'dead';
}

// --- lock record ------------------------------------------------------------

function lockRecord() {
  return {
    api_version: COVERAGE_LOCK_API,
    created_at_unix_ms: Date.now(),
    pid: process.pid,
    pid_ns: pidNamespace(),
    start_time: processStartTime(process.pid) ?? 'unknown',
    token: randomUUID().replaceAll('-', ''),
  };
}

function parseCoverageLock(raw, path) {
  let value;
  try {
    value = JSON.parse(raw);
  } catch (error) {
    throw new Error(`invalid coverage lock JSON at ${path}: ${error.message}`);
  }
  if (!value || Array.isArray(value) || typeof value !== 'object'
      || !Number.isSafeInteger(value.created_at_unix_ms) || value.created_at_unix_ms < 0
      || !Number.isSafeInteger(value.pid) || value.pid <= 0
      || typeof value.token !== 'string' || !/^[a-f0-9]{32}$/.test(value.token)) {
    throw new Error(`invalid coverage lock metadata at ${path}; manual recovery required`);
  }
  const shape = value.api_version === COVERAGE_LOCK_API ? COVERAGE_LOCK_FIELDS
    : value.api_version === LEGACY_LOCK_API ? LEGACY_LOCK_FIELDS : null;
  if (!shape || Object.keys(value).length !== shape.size
      || Object.keys(value).some((field) => !shape.has(field))
      || (shape === COVERAGE_LOCK_FIELDS
        && (typeof value.pid_ns !== 'string' || typeof value.start_time !== 'string'))) {
    throw new Error(`invalid coverage lock metadata at ${path}; manual recovery required`);
  }
  return value;
}

function readCoverageLock(path) {
  const before = lstatSync(path);
  if (!before.isFile() || before.isSymbolicLink()) {
    throw new Error(`unsafe coverage lock path is not a regular file: ${path}`);
  }
  const descriptor = openSync(path, fsConstants.O_RDONLY | fsConstants.O_NOFOLLOW);
  try {
    const actual = fstatSync(descriptor);
    if (!actual.isFile() || actual.dev !== before.dev || actual.ino !== before.ino
        || actual.size <= 0 || actual.size > COVERAGE_LOCK_MAX_BYTES) {
      throw new Error(`unsafe or oversized coverage lock at ${path}`);
    }
    return parseCoverageLock(readFileSync(descriptor, 'utf8'), path);
  } finally {
    closeSync(descriptor);
  }
}

function removeCandidate(path) {
  try {
    unlinkSync(path);
    return null;
  } catch (error) {
    return error?.code === 'ENOENT' ? null : error;
  }
}

function createLockCandidate(root) {
  if (!Number.isInteger(fsConstants.O_NOFOLLOW)) {
    throw new Error('coverage lock requires no-follow file support');
  }
  const record = lockRecord();
  const candidate = join(root, `.forge-coverage-lock-candidate-${process.pid}-${record.token}`);
  const flags = fsConstants.O_WRONLY | fsConstants.O_CREAT
    | fsConstants.O_EXCL | fsConstants.O_NOFOLLOW;
  const descriptor = openSync(candidate, flags, 0o600);
  const errors = [];
  try {
    writeFileSync(descriptor, JSON.stringify(record), 'utf8');
    fsyncSync(descriptor);
  } catch (error) { errors.push(error); }
  try { closeSync(descriptor); } catch (error) { errors.push(error); }
  if (errors.length > 0) {
    const cleanupError = removeCandidate(candidate);
    if (cleanupError) errors.push(cleanupError);
    throw new AggregateError(errors, 'coverage lock candidate creation failed closed');
  }
  return { candidate, record };
}

// --- stale-owner recovery ---------------------------------------------------

// A non-empty backup directory proves the previous owner died between moving an
// artifact out and restoring it: only a human can decide which copy is correct.
function blockingBackups(root) {
  let names;
  try {
    names = readdirSync(root);
  } catch (error) {
    throw new Error(`cannot inspect coverage backup directories under ${root}: ${error.message}`);
  }
  const blocking = [];
  for (const name of names.filter((entry) => entry.startsWith(BACKUP_PREFIX))) {
    const path = join(root, name);
    let entries;
    try {
      entries = readdirSync(path);
    } catch (error) {
      throw new Error(`cannot inspect coverage backup directory ${path}: ${error.message}`);
    }
    if (entries.length > 0) blocking.push(path);
    else { try { rmdirSync(path); } catch { /* another recoverer won */ } }
  }
  return blocking;
}

function recoverStaleLock(root, path, record) {
  const backups = blockingBackups(root);
  if (backups.length > 0) {
    throw new Error(
      `interrupted coverage artifact transaction at ${path}: owner pid ${record.pid} is gone but `
      + `${backups[0]} still holds user artifacts; restore or remove that directory, then delete `
      + `${path} (manual recovery required, never auto-stolen)`);
  }
  let current;
  try {
    current = readCoverageLock(path);
  } catch (error) {
    if (error?.code === 'ENOENT') return true; // another recoverer won the race
    throw error;
  }
  if (current.token !== record.token || current.pid !== record.pid
      || current.created_at_unix_ms !== record.created_at_unix_ms) {
    return false; // ownership changed between read and unlink; re-evaluate
  }
  try {
    unlinkSync(path);
  } catch (error) {
    if (error?.code !== 'ENOENT') throw error;
  }
  process.stderr.write(
    `forge-coverage: recovered a stale coverage lock left by pid ${record.pid} at ${path}\n`);
  return true;
}

// --- acquire / release ------------------------------------------------------

function waitOrDeadline(deadline, record, path) {
  if (Date.now() >= deadline) {
    throw new Error(
      `timed out waiting for a live coverage lock owner (pid ${record.pid}, started `
      + `${record.created_at_unix_ms}) at ${path}; if that process is gone, delete the file`);
  }
  Atomics.wait(coverageLockWaitCell, 0, 0, COVERAGE_LOCK_POLL_MS);
}

// settleHeldLock handles one EEXIST observation: recover a provably stale lock,
// otherwise wait (bounded) for the owner. An INDETERMINATE owner — legacy record,
// private PID namespace, or no procfs — is respected while it looks fresh: a lock
// older than the whole wait window cannot still belong to a live probe, so it is
// recovered under the same no-backup rule. Without that, an acceptance worker
// that died inside `unshare --pid` (pid 2 in its own namespace) would poison
// every later run until a human deleted a hidden dotfile.
function settleHeldLock(root, path, deadline) {
  let current;
  try {
    current = readCoverageLock(path);
  } catch (error) {
    if (error?.code === 'ENOENT') return; // released while we looked: retry
    throw error;
  }
  const state = ownerState(current);
  const staleByAge = Date.now() - current.created_at_unix_ms > COVERAGE_LOCK_WAIT_MS;
  const recoverable = state === 'dead'
    || (state === 'unknown' && (staleByAge || Date.now() >= deadline));
  if (recoverable) {
    if (!recoverStaleLock(root, path, current)) {
      waitOrDeadline(deadline, current, path);
    }
  } else if (Date.now() >= deadline) {
    waitOrDeadline(deadline, current, path); // live owner: never stolen
  } else {
    Atomics.wait(coverageLockWaitCell, 0, 0, COVERAGE_LOCK_POLL_MS);
  }
}

export function acquireCoverageLock(root) {
  const path = join(root, COVERAGE_LOCK_FILE);
  const owner = createLockCandidate(root);
  const deadline = Date.now() + COVERAGE_LOCK_WAIT_MS;
  let acquired = false;
  try {
    while (!acquired) {
      try {
        linkSync(owner.candidate, path);
        acquired = true;
      } catch (error) {
        if (error?.code !== 'EEXIST') throw error;
        settleHeldLock(root, path, deadline);
      }
    }
    const cleanupError = removeCandidate(owner.candidate);
    if (cleanupError) throw cleanupError;
    return { path, record: owner.record };
  } catch (error) {
    const cleanupError = removeCandidate(owner.candidate);
    if (acquired) {
      try { releaseCoverageLock({ path, record: owner.record }); }
      catch (releaseError) { throw new AggregateError([error, releaseError], error.message); }
    }
    if (cleanupError) throw new AggregateError([error, cleanupError], error.message);
    throw error;
  }
}

function releaseCoverageLock(lock) {
  const current = readCoverageLock(lock.path);
  if (current.pid !== lock.record.pid || current.token !== lock.record.token) {
    throw new Error(`coverage lock ownership changed; refusing removal: ${lock.path}`);
  }
  unlinkSync(lock.path);
}

// --- artifact transaction ---------------------------------------------------

function coverageArtifactExists(path, root) {
  try {
    assertCoveragePathParents(root, path, 'coverage artifact path');
    lstatSync(path);
    return true;
  } catch (error) {
    if (error?.code === 'ENOENT') return false;
    throw error;
  }
}

function restoreCoverageArtifacts(entries, root) {
  const errors = [];
  for (const entry of [...entries].reverse()) {
    try {
      assertCoveragePathParents(root, entry.path, 'coverage artifact path');
      if (existsSync(entry.path)) throw new Error(`restore target exists: ${entry.path}`);
      renameSync(entry.backup, entry.path);
    } catch (error) {
      errors.push(error);
    }
  }
  return errors;
}

function preserveCoverageArtifacts(paths, root) {
  const present = paths.filter((path) => coverageArtifactExists(path, root));
  if (present.length === 0) return { directory: null, entries: [] };
  const directory = mkdtempSync(join(root, BACKUP_PREFIX));
  const entries = [];
  try {
    for (const [index, path] of present.entries()) {
      const backup = join(directory, `artifact-${index}`);
      renameSync(path, backup);
      entries.push({ path, backup });
    }
  } catch (error) {
    const errors = [error, ...restoreCoverageArtifacts(entries, root)];
    try { rmdirSync(directory); } catch (cleanupError) { errors.push(cleanupError); }
    throw new AggregateError(errors, `coverage artifact preservation failed; inspect ${directory}`);
  }
  return { directory, entries };
}

function finalizeCoverageArtifacts(paths, preserved, root) {
  const errors = [];
  for (const path of paths) {
    try {
      assertCoveragePathParents(root, path, 'coverage artifact path');
      rmSync(path, { recursive: true, force: true });
    } catch (error) { errors.push(error); }
  }
  errors.push(...restoreCoverageArtifacts(preserved.entries, root));
  if (preserved.directory && errors.length === 0) {
    try { rmdirSync(preserved.directory); } catch (error) { errors.push(error); }
  }
  return errors;
}

function runCoverageArtifactTransaction(paths, root, operation) {
  const preserved = preserveCoverageArtifacts(paths, root);
  let value;
  let operationError;
  try {
    value = operation();
  } catch (error) {
    operationError = error;
  }
  const errors = finalizeCoverageArtifacts(paths, preserved, root);
  if (!operationError && errors.length === 0) return value;
  if (operationError && errors.length === 0) throw operationError;
  if (operationError) errors.unshift(operationError);
  const location = preserved.directory ? `; inspect ${preserved.directory}` : '';
  throw new AggregateError(errors, `coverage artifact restoration failed closed${location}`);
}

export function runPreservingCoverageArtifacts(paths, root, operation) {
  const lock = acquireCoverageLock(root);
  let value;
  let transactionError;
  try {
    value = runCoverageArtifactTransaction(paths, root, operation);
  } catch (error) {
    transactionError = error;
  }
  let releaseError;
  try { releaseCoverageLock(lock); } catch (error) { releaseError = error; }
  if (transactionError && releaseError) {
    throw new AggregateError(
      [transactionError, releaseError], 'coverage transaction and lock release failed closed');
  }
  if (transactionError) throw transactionError;
  if (releaseError) throw releaseError;
  return value;
}
