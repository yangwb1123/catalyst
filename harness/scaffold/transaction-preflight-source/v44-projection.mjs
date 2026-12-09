// Test-only inverse: pure byte restoration for each precisely owned source file.
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { join } from 'node:path';

import { TRANSACTION_PREFLIGHT_COPIED_FILES } from './copy-fragment.mjs';
import {
  REGISTRY_V45_OWNER_EDITS,
} from './v44-owner-edits.mjs';

const POLICY = join('.agent', 'engineering', 'governance-contracts.yml');
export const REGISTRY_V45_POLICY_SHA256 = REGISTRY_V45_OWNER_EDITS[POLICY][1];
export const REGISTRY_V45_ADDED_FILES = TRANSACTION_PREFLIGHT_COPIED_FILES;
export const REGISTRY_V45_SHARED_OWNER_FILES = Object.freeze(Object.keys(REGISTRY_V45_OWNER_EDITS));

function sha256(bytes) {
  return createHash('sha256').update(bytes).digest('hex');
}

export function projectRegistryV44Owner(relative, bytes) {
  const [predecessor, active, edits] = REGISTRY_V45_OWNER_EDITS[relative];
  assert.equal(sha256(bytes), active, 'frozen Registry v45 owner bytes drifted: ' + relative);
  const chunks = [];
  let cursor = 0;
  for (const [offset, removed, inserted] of edits) {
    assert(offset >= cursor && removed >= 0 && offset + removed <= bytes.length,
      'invalid Registry v45 reverse edit: ' + relative);
    chunks.push(bytes.subarray(cursor, offset), Buffer.from(inserted, 'base64'));
    cursor = offset + removed;
  }
  const result = Buffer.concat([...chunks, bytes.subarray(cursor)]);
  assert.equal(sha256(result), predecessor, 'frozen Registry v44 owner bytes drifted: ' + relative);
  return result;
}

// Older portable-slice manifests keep their historical raw digests. If v45
// changed a pinned owner, prove its active digest before checking the exact v44
// bytes; the actual copy is still compared against the unprojected v45 source.
export function registryV44PinBytes(relative, bytes) {
  return Object.hasOwn(REGISTRY_V45_OWNER_EDITS, relative)
    ? projectRegistryV44Owner(relative, bytes) : bytes;
}
