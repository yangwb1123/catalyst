import { join } from 'node:path';

export const TRANSACTION_PREFLIGHT_COPIED_FILES = Object.freeze([
  join('docs', 'adr', 'ADR-0150-declared-decision-transaction-consistency-preflight-v1.md'),
  join('docs', 'adr', 'ADR-0154-transaction-preflight-source-governance-registry-v45.md'),
  join('harness', 'governance_engineering', 'transaction_preflight_candidate.py'),
  join('harness', 'governance_engineering', 'transaction_preflight_governance.py'),
  join('harness', 'governance_engineering', 'registry_version.py'),
]);
