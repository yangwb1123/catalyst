// Test-only inverse of Registry v44: remove exact24 and restore frozen v43.
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { existsSync, lstatSync, readFileSync, rmSync, rmdirSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

import { copiedProjection, renderScaffoldState, SCAFFOLD_STATE_FILE } from './forge-init.mjs';
import {
  PLANNING_OWNER_GRAPH_EXPECTED_FILES, PLANNING_OWNER_GRAPH_PACKAGE,
  PLANNING_OWNER_GRAPH_STANDALONE,
} from './planning-capability-owner-graph-snapshot-copy-fragment.mjs';
import { readFileNoFollow, writeFileNoFollow } from './scaffold-fs.mjs';
import {
  REGISTRY_V44_POLICY_SHA256, REGISTRY_V45_ADDED_SHA256, REGISTRY_V45_OWNER_EDITS,
} from './transaction-preflight-source/v44-owner-edits.mjs';
import {
  projectRegistryV44Owner, REGISTRY_V45_ADDED_FILES, REGISTRY_V45_POLICY_SHA256,
  REGISTRY_V45_SHARED_OWNER_FILES,
} from './transaction-preflight-source/v44-projection.mjs';

const POLICY = join('.agent', 'engineering', 'governance-contracts.yml');
export const REGISTRY_V43_POLICY_SHA256 =
  'ae4fe029446f18a621ab1f88df5e095c306b74ce4ef2d8263752863af440651b';
export { REGISTRY_V44_POLICY_SHA256 };

export const REGISTRY_V43_OWNER_SHA256 = Object.freeze({
  '.agent/AGENTS.md': '6fda7e9b4a9fb441526a60e993905ef32315a515f47e87cde1e0faae4d105ed8',
  '.agent/engineering/README.md': '8c21488a84f353c5192f536efcf0333fb75d0d9e48ac431aedbe690a99a79c76',
  '.agent/engineering/activation.yml': 'cc1c77784b13bbeb95d6faf3d99f445a8aa559da3e5e71c68ad16b40c200f07f',
  '.agent/engineering/detectors.yml': 'd175f295b0bdb86fcd328dda6d6f5b35d031a2927a14095e8884ec4b63e81925',
  '.agent/engineering/disciplines.yml': '72d5f2a8237aebdf85768a3ee8a5e3cea82f34019582ad232fc9fe3b739db7b9',
  [POLICY]: REGISTRY_V43_POLICY_SHA256,
  '.arch/rules.yaml': '761f33344504c30841e1d1cce48e76c4e1f5bb0a12b92c6bb230e2053ddc58e5',
  'docs/design/ai-engineering-os/governance-contracts.md': 'b70f4d68fcc6300a1f457aafc39c2e04b77b33e18910f6784598b530b7cc88c4',
  'harness/agent_engineering/contract.py': '4fc6b412c95c7b06e90a0f29dcac4915fc548dc88941630c0da7316b54942b9e',
  'harness/agent_engineering/support.py': '517fe8a837bd479080a2312d59b993f38bef27797ea916550c9a2ea512d631d4',
  'harness/evolve_locator_observation_producer/test_governance.py': '1859cac87ff6b327a499cbb038e936c27c475d7b99babc11acd87a5d628bcb21',
  'harness/governance_engineering/authenticated_adr_approval_candidate.py': '2b98b75bc35e5430fe5dd92ea558c4947e8f5fb7682681741198e45e34333129',
  'harness/governance_engineering/authenticated_adr_lifecycle_authority_evidence.py': '7ea2098f4bc8972188640c33516ca74dcb9191589a4ea46eb654e2e6c89df72d',
  'harness/governance_engineering/authenticated_adr_lifecycle_candidate.py': '16ef38ec7787d9faed63d5140326672923148e8001227ef1f4a6522e2b08ffab',
  'harness/governance_engineering/change_intake_orchestration_portable.py': '2c20c35e7fad15079124866947f3d55587f1b042a8b077774bf282d08f824e65',
  'harness/governance_engineering/decision_capsule_structural_replay_candidate.py': 'a337698488ddf1b908c1e8888fba785b3aadb64c0a0514716b970436272a9a17',
  'harness/governance_engineering/kernel_decision_reference_candidate.py': '7abc80eded230bf4ea606f06a02f0c14165d608c6cd658cb44c95745893dcb06',
  'harness/governance_engineering/kernel_operational_reference_candidate.py': 'b34861e6f9c54b9348e19332f16b9898e1599581eebe11fe0d7d7af627a6e539',
  'harness/governance_engineering/legacy_governance_read_import_candidate.py': '387bae3949065ec716933ea33f53b46a8a0caa6c92f57984eb03c50af3103bc8',
  'harness/governance_engineering/registry_contract.py': '41d76130cc6fae37d689f208ac2a9e6d5e7c952d735d3ef7cdfa0e092da2f60f',
  'harness/governance_engineering/test_adr_governance_portable.py': '734408f90233d975e8e2526c00be4bb946331bccf6fff89ba5dd6de8c19e4558',
  'harness/governance_engineering/test_authenticated_adr_approval_candidate.py': '1dd8b412b7f09ddc0610e53905b804be30b282b97eff7e905deb6340fbbfa1f0',
  'harness/governance_engineering/test_authenticated_adr_lifecycle_authority_evidence.py': 'd3481d4a694b3a68fa7dd631e45eab415750775d56243a7a42f5ddb7411a44d2',
  'harness/governance_engineering/test_authenticated_adr_lifecycle_candidate.py': '4e03297b2e2d156c3ca7f23983c8e729be24f7e97fe978d1ca9e23a3fef712e4',
  'harness/governance_engineering/test_change_impact_cost_risk_portable.py': 'f8dcafdea2d01eb6de4412e2189f4a0a8101958067058474d5981c6133f16983',
  'harness/governance_engineering/test_change_intake_orchestration_portable.py': '4a663bae57798c920c65080d1b401223cff1df0684712dff165781005bf84d9c',
  'harness/governance_engineering/test_context_package.py': 'b7787af8ed3835a861dfeb0e91fd26c0be2dbc7659afc0bc68576cf27092f7e6',
  'harness/governance_engineering/test_decision_capsule_structural_replay_candidate.py': 'bb7342f52c4e80f85885bbfa360c67b6eab4c3c8c3bfddb467dfee905bae3e24',
  'harness/governance_engineering/test_evidence_claim_portable.py': '5240f758568337f941fc45a018279e1f4ab0365ac586e64a1199098cd084afa1',
  'harness/governance_engineering/test_go_package_dependency_graph_observation_producer.py': 'c44ef841661898db946d6f828c70047be0f7e1068d3136e75b8b2832a3a0d1f0',
  'harness/governance_engineering/test_kernel_decision_reference_candidate.py': 'adcf59915ca5fe13a091d0e40226616b139ea6991a54fa17da59daa1fe33cac0',
  'harness/governance_engineering/test_kernel_operational_reference_candidate.py': '1bbb70b8a027e7bc24f7fc391ae3cc7e2e2eebf3a31c51d488f78f672c2fab46',
  'harness/governance_engineering/test_knowledge_graph_curation_portable.py': '48d9fdf74e4d1b0ed3e7b67939f472b83d0eb0bd10b51ba5af2b9e17de97798e',
  'harness/governance_engineering/test_knowledge_update_proposal.py': 'ba0354c2d07fdd0eea8ef065be81d74f50f5021c4b8f7ac1be2bc7019b402c87',
  'harness/governance_engineering/test_legacy_governance_read_import_candidate.py': 'c01e9a7d3c2d73af09888a7d8dd2652e41cacd594c707187be39266205140211',
  'harness/governance_engineering/test_policy_authority_portable.py': '88329437d35cf0461e38a6fdf6eebc4b24cdf854504031fa42f06aec17c80f28',
  'harness/governance_engineering/test_work_intent_candidate.py': '5304a14eb1670450e0b13e4b4e70b760310d29c4bb16066f37618becbad30c7d',
  'harness/governance_engineering/work_intent_candidate.py': 'ed038458dff37554edbef2d95fba97daab0cfa331067b8354fb9001c17d42032',
  'harness/governance_engineering_check.py': '797de12da8dba388b9d5d276f9e8acc6d0a59a749c93ee52d64207ca7956e9c5',
  'harness/test_governance_engineering_integration.py': '8572a3c0c95633c156cf4191aada8385dafd14e274e2839eebf5075871a4f50b',
  'harness/test_governance_evolve_locator_integration.py': '096e7eb0e93a2055c902cc965ab26bf71cabf52f21c51292b704d56d931ad83f',
  'harness/test_governance_local_command_observation_producer_integration.py': 'ac0d555a6b9aaf0dff3c3e537ec68bd94c086055a220c6bb8fe1356e8eb40a94',
  'harness/test_local_go_package_impact_prescan_registry.py': 'e4be74b0cfb8b8abe3d07ec8b70d1fa52c00da080a3f3fb71b7d66328e22a2c0',
  'harness/governance_engineering/authorized_transaction_spec_unsigned_projection_candidate.py': 'c0fa1943001deb0bb226451fa932eec8cba1d90b19280263e3c84589087fb647',
  'harness/governance_engineering/test_authorized_transaction_spec_unsigned_projection_candidate.py': '1e24b447bc19bcf85ff44af19bbaf6699700bd5db24b1c55e4ba8158a463a584',
  'harness/governance_engineering/proposal_bound_grant_request_candidate.py': 'ac21947e2b8af22ec6bd3823994aa03f733e1c4437ec0401a2de4e440e1a2ec4',
  'harness/governance_engineering/test_proposal_bound_grant_request_candidate.py': 'd6b1a75630151f52f2085d717e9bcb9ff3fe12ea6a22b11df53b05c061758edb',
  'harness/governance_engineering/grant_request_set_candidate.py': '2a6043539cb0ac3ff4214644531a7611fd6dbaa3f4c40c2ebf4252de44ef2033',
  'harness/governance_engineering/test_grant_request_set_candidate.py': '2478ed087d2ee64e3fd8d66ae440d20228436d95f2f05ed7ce468c9a53b5a858',
});

export const REGISTRY_V44_ADDED_FILES = PLANNING_OWNER_GRAPH_EXPECTED_FILES;
export const REGISTRY_V44_SHARED_OWNER_FILES =
  Object.freeze(Object.keys(REGISTRY_V43_OWNER_SHA256));

const V44_MARKERS = [
  'planning_capability_owner_graph_snapshot', 'planning-capability-owner-graph-snapshot',
  'planning-capability-owner-partial-graph-snapshot', 'planningownergraphsnapshot',
  'ADR-0139', 'Registry v44', 'registry-v44', 'is_v44', REGISTRY_V44_POLICY_SHA256,
];
const GRAPH_BINDING_SUFFIX = '_and_proposed_planning_capability_owner_partial_graph_snapshot_'
  + 'v1_candidate_with_source_only_python_distribution_and_catalyst_repository_only_go_parity';

function sha256(bytes) {
  return createHash('sha256').update(bytes).digest('hex');
}

function sourceBytes(root, relative) {
  return readFileNoFollow(join(root, relative), relative);
}

function assertAddedFiles(root) {
  assert.deepEqual(Object.keys(REGISTRY_V45_ADDED_SHA256).sort(), [...REGISTRY_V45_ADDED_FILES].sort());
  for (const relative of REGISTRY_V45_ADDED_FILES) {
    assert.equal(sha256(sourceBytes(root, relative)), REGISTRY_V45_ADDED_SHA256[relative],
      'frozen Registry v45 added file drifted: ' + relative);
  }
}

export function registryV44SourceProjection(sourceRoot) {
  const raw = sourceBytes(sourceRoot, POLICY);
  const active = /^version: 45$/m.test(raw.toString('utf8'));
  if (active) assert.equal(sha256(raw), REGISTRY_V45_POLICY_SHA256, 'frozen Registry v45 policy bytes drifted');
  const added = new Set(active ? REGISTRY_V45_ADDED_FILES : []);
  return {
    files: copiedProjection(sourceRoot).filter((relative) => !added.has(relative)),
    read(relative) {
      assert(!added.has(relative), 'path absent from Registry v44 source projection: ' + relative);
      const raw = sourceBytes(sourceRoot, relative);
      return active && Object.hasOwn(REGISTRY_V45_OWNER_EDITS, relative)
        ? projectRegistryV44Owner(relative, raw).toString('utf8') : raw.toString('utf8');
    },
  };
}

function ledger(root) {
  const state = JSON.parse(sourceBytes(root, SCAFFOLD_STATE_FILE));
  assert.equal(state.version, 1, 'Registry projection must retain ledger v1');
  assert(Array.isArray(state.copied) && new Set(state.copied).size === state.copied.length,
    'Registry projection expects unique copied paths');
  return state.copied;
}

export function seedRegistryV44Projection(target) {
  const policy = sha256(sourceBytes(target, POLICY));
  if (policy === REGISTRY_V44_POLICY_SHA256) return;
  assert.equal(policy, REGISTRY_V45_POLICY_SHA256,
    'Registry v44 seed expects the frozen active Registry v45 source');
  const copied = ledger(target);
  const added = new Set(REGISTRY_V45_ADDED_FILES);
  assert([...added, ...REGISTRY_V45_SHARED_OWNER_FILES].every((name) => copied.includes(name)),
    'Registry v44 seed requires complete v45 ledger ownership');
  assertAddedFiles(target);
  const restored = REGISTRY_V45_SHARED_OWNER_FILES.map((name) => [name, projectRegistryV44Owner(name, sourceBytes(target, name))]);
  for (const relative of added) rmSync(join(target, relative));
  for (const [relative, bytes] of restored) writeFileNoFollow(join(target, relative), bytes, relative);
  writeFileNoFollow(join(target, SCAFFOLD_STATE_FILE),
    renderScaffoldState(copied.filter((name) => !added.has(name))), SCAFFOLD_STATE_FILE);
}

export function assertRegistryV44Projection(target, sourceRoot) {
  const copied = ledger(target);
  const projected = registryV44SourceProjection(sourceRoot);
  assert.deepEqual(copied, projected.files, 'v44 copied projection must match frozen ledger order and membership');
  assert.equal(sha256(sourceBytes(target, POLICY)), REGISTRY_V44_POLICY_SHA256);
  for (const relative of REGISTRY_V45_ADDED_FILES) {
    assert.throws(() => lstatSync(join(target, relative)), { code: 'ENOENT' });
  }
  for (const relative of REGISTRY_V45_SHARED_OWNER_FILES) {
    assert.equal(sha256(sourceBytes(target, relative)), REGISTRY_V45_OWNER_EDITS[relative][0],
      'frozen Registry v44 owner bytes drifted: ' + relative);
    assert.equal(lstatSync(join(target, relative)).mode & 0o777,
      lstatSync(join(sourceRoot, relative)).mode & 0o777, 'v44 mode drifted: ' + relative);
  }
}

function hasV44Surface(text) {
  return V44_MARKERS.some((marker) => text.includes(marker))
    || /(?:^version: 44$|"version": 44|version"\) != 44|\["version"\], 44|44, self\.policy\["version"\])/m.test(text);
}

export function discoveredRegistryV44OwnerFiles(sourceRoot) {
  const added = new Set(REGISTRY_V44_ADDED_FILES);
  const v44 = registryV44SourceProjection(sourceRoot);
  return v44.files.filter((relative) => !added.has(relative) && hasV44Surface(v44.read(relative)));
}

function replaceRegistryVersionV43(text) {
  return text.replaceAll(REGISTRY_V44_POLICY_SHA256, REGISTRY_V43_POLICY_SHA256)
    .replaceAll('is_v44', 'is_v43')
    .replaceAll('Registry v44', 'Registry v43')
    .replaceAll('version: 44\n', 'version: 43\n')
    .replaceAll('"version": 44', '"version": 43')
    .replaceAll('data.get("version") != 44', 'data.get("version") != 43')
    .replaceAll('data["version"], 44', 'data["version"], 43')
    .replaceAll('policy["version"], 44', 'policy["version"], 43')
    .replaceAll('self.policy["version"], 44', 'self.policy["version"], 43')
    .replaceAll('44, self.policy["version"]', '43, self.policy["version"]')
    .replaceAll('canonical v44 value', 'canonical v43 value');
}

function stripRequired(text, pattern, label, replacement = '') {
  const result = text.replace(pattern, replacement);
  assert.notEqual(result, text, 'Registry v44 owner boundary drifted: ' + label);
  return result;
}

function projectPolicy(text) {
  let result = stripRequired(text, GRAPH_BINDING_SUFFIX, 'policy runtime binding');
  result = stripRequired(result,
    /\nplanning_capability_owner_graph_snapshot_v1_candidate_contract:\n[\s\S]*?(?=\nchange_intake_orchestration_portable_validation:)/,
    'policy candidate');
  result = stripRequired(result,
    /^  planning_capability_owner_graph_snapshot_v1_[^\n]*\n(?: {4}[^\n]*\n)*/gm,
    'policy refs, pins and implementations');
  return stripRequired(result, /^  - ADR-0138\/0139 [^\n]*\n/m, 'policy non-capability');
}

function projectDisciplines(text) {
  return [0, 1, 2, 3, 6].reduce((result, index) =>
    stripRequired(result, ', ' + PLANNING_OWNER_GRAPH_STANDALONE[index].replace(/\\/g, '/'),
      'discipline asset ' + index), text);
}

function projectArchitecture(text) {
  const result = stripRequired(text, /# 2026-11-24: ADR-0139[^\n]*\n(?:#[^\n]*\n)*/,
    'architecture budget notes');
  return stripRequired(result, /^  max_files: 76[^\n]*$/m, 'file budget',
    '  max_files: 73       # actual 72 non-test harness/scaffold files + headroom 1');
}

function projectRegistryContract(text) {
  let result = stripRequired(text,
    '        "and_rust_parity_and_proposed_planning_capability_owner_partial_graph_snapshot_"\n'
      + '        "v1_candidate_with_source_only_python_distribution_and_catalyst_repository_only_go_parity"\n',
    'registry checker runtime binding', '        "and_rust_parity"\n');
  result = stripRequired(result,
    /^    "planning_capability_owner_graph_snapshot_v1_candidate_contract",\n/m,
    'registry checker candidate');
  result = stripRequired(result, '    **OWNER_GRAPH_PIN_TARGETS,\n', 'registry checker pins');
  return stripRequired(result,
    'from .planning_capability_owner_graph_snapshot_candidate import POLICY_PIN_TARGETS as OWNER_GRAPH_PIN_TARGETS\n',
    'registry checker pins import');
}

function projectGovernanceCheck(text) {
  const result = stripRequired(text,
    ', planning_capability_owner_graph_snapshot_candidate as _owner_graph_candidate',
    'aggregate checker import');
  return stripRequired(result, ', _owner_graph_candidate.integration_issues,',
    'aggregate checker call', ',');
}

function projectIntegrationTest(text) {
  return stripRequired(text,
    /\n    def test_planning_owner_graph_drift_reaches_main_governance_aggregator\(self\):\n[\s\S]*?(?=\n    def test_)/,
    'aggregator regression');
}

const PROJECTORS = {
  [POLICY]: projectPolicy,
  '.agent/engineering/activation.yml': (text) => stripRequired(text,
    /^  planning_capability_owner_graph_snapshot_v1_[^\n]*\n/gm, 'activation refs'),
  '.agent/engineering/detectors.yml': (text) => stripRequired(text,
    /\n  - id: governance\.planning_capability_owner_graph_snapshot_v1_candidate\n[\s\S]*$/, 'detector'),
  '.agent/engineering/disciplines.yml': projectDisciplines,
  '.arch/rules.yaml': projectArchitecture,
  'harness/agent_engineering/contract.py': (text) => stripRequired(text,
    /^    "planning_capability_owner_graph_snapshot_v1_[^\n]*": \(\n[\s\S]*?^    \),\n/gm,
    'agent contract refs'),
  'harness/agent_engineering/support.py': (text) => stripRequired(text,
    '        "forge-core/internal/planningownergraphsnapshot",\n', 'Go parity inventory'),
  'harness/governance_engineering/registry_contract.py': projectRegistryContract,
  'harness/governance_engineering_check.py': projectGovernanceCheck,
  'harness/test_governance_engineering_integration.py': projectIntegrationTest,
};

const DOCUMENTATION = {
  '.agent/AGENTS.md': /\nADR-0138\/0139 [^\n]+\n$/,
  '.agent/engineering/README.md': /\nADR-0138\/0139 [^\n]+\n$/,
  'docs/design/ai-engineering-os/governance-contracts.md':
    /\n### ADR-0139 Planning Capability Owner Partial Graph Snapshot Governance\n[\s\S]*$/,
};

export function projectRegistryV43Owner(relative, text) {
  const docBlock = DOCUMENTATION[relative];
  if (docBlock) return stripRequired(text, docBlock, relative);
  const projector = PROJECTORS[relative];
  return replaceRegistryVersionV43(projector ? projector(text) : text);
}

// Older discovery passes consume v43's actual source view first. For source
// trees that already have an older policy, do not reinterpret their bytes.
export function registryV43SourceProjection(sourceRoot) {
  const v44 = registryV44SourceProjection(sourceRoot);
  const active = v44.read(POLICY);
  const isV44 = /^version: 44$/m.test(active);
  const added = new Set(isV44 ? REGISTRY_V44_ADDED_FILES : []);
  return {
    files: v44.files.filter((relative) => !added.has(relative)),
    read(relative) {
      const text = v44.read(relative);
      return isV44 && Object.hasOwn(REGISTRY_V43_OWNER_SHA256, relative)
        ? projectRegistryV43Owner(relative, text) : text;
    },
  };
}

export function seedRegistryV43Projection(target) {
  const policy = sha256(readFileSync(join(target, POLICY)));
  if (policy === REGISTRY_V43_POLICY_SHA256) return;
  seedRegistryV44Projection(target);
  const projected = REGISTRY_V44_SHARED_OWNER_FILES.map((relative) => {
    const path = join(target, relative);
    const before = readFileSync(path, 'utf8');
    const after = projectRegistryV43Owner(relative, before);
    assert.notEqual(after, before, 'v44 owner did not project to v43: ' + relative);
    assert.equal(sha256(after), REGISTRY_V43_OWNER_SHA256[relative],
      'frozen Registry v43 owner bytes drifted: ' + relative);
    return [path, after];
  });
  const statePath = join(target, SCAFFOLD_STATE_FILE);
  const state = JSON.parse(readFileSync(statePath, 'utf8'));
  const added = new Set(REGISTRY_V44_ADDED_FILES);
  for (const relative of added) rmSync(join(target, relative));
  rmdirSync(join(target, PLANNING_OWNER_GRAPH_PACKAGE));
  writeFileSync(statePath, renderScaffoldState(state.copied.filter((name) => !added.has(name))));
  for (const [path, bytes] of projected) writeFileSync(path, bytes);
}

export function assertRegistryV43Projection(target, sourceRoot) {
  assert.equal(REGISTRY_V44_ADDED_FILES.length, 24);
  assert.equal(REGISTRY_V44_SHARED_OWNER_FILES.length, 49);
  assert.deepEqual(discoveredRegistryV44OwnerFiles(sourceRoot).sort(),
    [...REGISTRY_V44_SHARED_OWNER_FILES].sort(), 'Registry v44 exact49 owner inventory drifted');
  const state = JSON.parse(readFileSync(join(target, SCAFFOLD_STATE_FILE), 'utf8'));
  assert.equal(state.version, 1, 'v43 projection must retain ledger v1');
  for (const relative of REGISTRY_V44_ADDED_FILES) {
    assert.equal(existsSync(join(target, relative)), false, 'unexpected v44 path: ' + relative);
    assert.equal(state.copied.includes(relative), false, 'unexpected v44 ledger claim: ' + relative);
  }
  for (const relative of REGISTRY_V44_SHARED_OWNER_FILES) {
    const path = join(target, relative);
    const bytes = readFileSync(path);
    assert.equal(sha256(bytes), REGISTRY_V43_OWNER_SHA256[relative],
      'frozen Registry v43 owner bytes drifted: ' + relative);
    assert.equal(hasV44Surface(bytes.toString('utf8')), false, 'v44 residue: ' + relative);
    const info = lstatSync(path);
    assert.equal(info.isFile(), true, 'expected a regular v43 owner: ' + relative);
    assert.equal(info.mode & 0o777, lstatSync(join(sourceRoot, relative)).mode & 0o777);
    assert.equal(info.nlink, 1, 'unexpected v43 owner link count: ' + relative);
    assert.equal(state.copied.includes(relative), true, 'missing v43 ledger claim: ' + relative);
  }
}
