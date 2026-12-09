// ADR-0138/0139: exact24 Python/source-governance files. Catalyst Go parity
// remains repository-only; the two prerequisite fragments retain ownership.
import { join } from 'node:path';

export const PLANNING_OWNER_GRAPH_PACKAGE = join(
  'harness', 'planning_capability_owner_graph_snapshot_contract');
export const PLANNING_OWNER_GRAPH_PACKAGE_NAMES = Object.freeze([
  '__init__.py', 'codec.py', 'constants.py', 'coverage.py', 'derive.py',
  'edges.py', 'fixture.py', 'inputs.py', 'nodes.py', 'provenance.py', 'records.py',
  'request.py', 'shapes.py', 'snapshot.py', 'validation.py',
]);

const stem = 'planning_capability_owner_graph_snapshot';
export const PLANNING_OWNER_GRAPH_CHECKER = join('harness', `${stem}_contract_check.py`);
export const PLANNING_OWNER_GRAPH_SEMANTIC_TEST = join('harness', `test_${stem}_contract.py`);
export const PLANNING_OWNER_GRAPH_ADVERSARIAL_TEST = join('harness', `test_${stem}_adversarial.py`);
export const PLANNING_OWNER_GRAPH_CANDIDATE = join(
  'harness', 'governance_engineering', `${stem}_candidate.py`);
export const PLANNING_OWNER_GRAPH_GOVERNANCE_TEST = join(
  'harness', 'governance_engineering', `test_${stem}_candidate.py`);

export const PLANNING_OWNER_GRAPH_STANDALONE = Object.freeze([
  join('docs', 'adr', 'ADR-0138-planning-capability-owner-partial-graph-snapshot-v1.md'),
  join('docs', 'contracts', 'graph-snapshot-planning-capability-owner-v1.schema.json'),
  join('docs', 'contracts', 'fixtures', 'graph-snapshot-planning-capability-owner-v1.json'),
  PLANNING_OWNER_GRAPH_CHECKER,
  PLANNING_OWNER_GRAPH_SEMANTIC_TEST,
  PLANNING_OWNER_GRAPH_ADVERSARIAL_TEST,
  join('docs', 'adr',
    'ADR-0139-planning-capability-owner-partial-graph-snapshot-governance-registry-v44.md'),
  PLANNING_OWNER_GRAPH_CANDIDATE,
  PLANNING_OWNER_GRAPH_GOVERNANCE_TEST,
]);

export const PLANNING_OWNER_GRAPH_COPIED_FILES = Object.freeze([
  ...PLANNING_OWNER_GRAPH_STANDALONE.slice(0, 3),
  ...PLANNING_OWNER_GRAPH_PACKAGE_NAMES.map((name) => join(PLANNING_OWNER_GRAPH_PACKAGE, name)),
  ...PLANNING_OWNER_GRAPH_STANDALONE.slice(3),
]);
export const PLANNING_OWNER_GRAPH_EXPECTED_FILES = PLANNING_OWNER_GRAPH_COPIED_FILES;
