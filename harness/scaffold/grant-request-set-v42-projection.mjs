// Test-only inverse projection of Registry v43 into frozen Registry v42.
// It removes the GrantRequestSet exact16 and restores every prior-owned byte
// before the existing Registry v41 and older inverse projectors run.
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import {
  existsSync, lstatSync, readFileSync, rmSync, rmdirSync, writeFileSync,
} from 'node:fs';
import { join } from 'node:path';

import { GRANT_REQUEST_SET_EXPECTED_FILES } from './grant-request-set-copy-fragment.mjs';
import {
  renderScaffoldState, SCAFFOLD_STATE_FILE,
} from './forge-init.mjs';
import {
  registryV43SourceProjection, seedRegistryV43Projection,
} from './planning-capability-owner-graph-snapshot-v43-projection.mjs';

const POLICY = join('.agent', 'engineering', 'governance-contracts.yml');
const PACKAGE = join('harness', 'grant_request_set_contract');
export const REGISTRY_V42_POLICY_SHA256 =
  'bb718fe1c8ee96b43512b81f7517abf1fde2d66893dfbaa03a23bf61f5509c82';
const REGISTRY_V43_POLICY_SHA256 =
  'ae4fe029446f18a621ab1f88df5e095c306b74ce4ef2d8263752863af440651b';

export const REGISTRY_V42_OWNER_SHA256 = Object.freeze({
  '.agent/AGENTS.md': '3ad5a47ad23a617285b5eee87fd6d9eee20f84f0a90eecbcb46e1a04aa7b7f52',
  '.agent/engineering/README.md': '61e64747e99ca477c427bd4d5586dcfd70fb0d60ac7570365f584384e1167249',
  '.agent/engineering/activation.yml': 'f0fb3141d44944a2da43accb6572bac2f2939d23ca9ff06de6a090b361ce376c',
  '.agent/engineering/detectors.yml': 'bb11736be273216208dc3148ccd38716604167eaa20f3fab32afc34f82817f95',
  '.agent/engineering/disciplines.yml': 'f84586193c01793870209af7c604f76c82d752416c688bac2c98781a7f03e32b',
  [POLICY]: REGISTRY_V42_POLICY_SHA256,
  '.arch/rules.yaml': 'af67f7dd20bbcd2d09ed132ace14a3a0d45ced72abe9d78e8266d89e694ef0e3',
  'docs/design/ai-engineering-os/governance-contracts.md': '37c2b8a581da8dbc49d924446349aa8991d0633cb1644294e2357263149883d2',
  'harness/agent_engineering/contract.py': 'a33981024766371e1cb500f68f61a14d4bae82c91f22ef1ecc7a5580ece81765',
  'harness/agent_engineering/support.py': '7d4d77ea77345daadc231fc27ca2116bcf6357728e8ce24329e49ebd77e73875',
  'harness/evolve_locator_observation_producer/test_governance.py': 'f632a4c472a927cd6c47414f281d8177d5e4ed0f1268b707689043e259dc575d',
  'harness/governance_engineering/authenticated_adr_approval_candidate.py': '5bdec1d5e31b1f46d3f850f6b60cd3d6374b4b168671ec7724c9935147949ca3',
  'harness/governance_engineering/authenticated_adr_lifecycle_authority_evidence.py': '93cb61e45125a4ff8d828b8d81173811bc0bf628d02d41a2d51eee24264c3a1f',
  'harness/governance_engineering/authenticated_adr_lifecycle_candidate.py': '4e27bfa742cda7644e61bf5fa533ffe32caf48497fe9e1f4fdb79543bc83b6b8',
  'harness/governance_engineering/change_intake_orchestration_portable.py': '7ef58d937df0a08be4c8f95341c049f5c577016df0efdd58a0367bdf61137ca0',
  'harness/governance_engineering/decision_capsule_structural_replay_candidate.py': '8b6a15a50b70f2031239bce1d16410124a6151a15a9bcf2627229b81afdbc9f2',
  'harness/governance_engineering/kernel_decision_reference_candidate.py': 'a5554b97dfe825576fe2545e8f1ced7bdef62c18531107f233f0ae1e73e01669',
  'harness/governance_engineering/kernel_operational_reference_candidate.py': 'e171602badc1d761025b172a63290a946c49eeef3f6629161e4f97b51424c72c',
  'harness/governance_engineering/legacy_governance_read_import_candidate.py': 'd48215ff3e7f08cb04e3b6cab3b027847b2831e0c1b3a105203d380775afbf5a',
  'harness/governance_engineering/registry_contract.py': 'd38f745c92fdae70fea9664d50ea72625c846da7bcf3c91edb4dd12dba027e67',
  'harness/governance_engineering/test_adr_governance_portable.py': '209bd89fd5a1a341faced579e1944fd0a535307bd50fa92bd3e42e42803b5aee',
  'harness/governance_engineering/test_authenticated_adr_approval_candidate.py': 'eb6ed177549ea641f36e8c29df346c9c339da0528126425a3fde1ff73e4a3d5f',
  'harness/governance_engineering/test_authenticated_adr_lifecycle_authority_evidence.py': '2fff1718794c78de3407b9b617c7f2706d1f0e6df8ff05e5de08f5933700dc87',
  'harness/governance_engineering/test_authenticated_adr_lifecycle_candidate.py': 'c5606f5e41b54978a034a5ff0249f9f78b5d6d3fc67ca7125027f46a75027595',
  'harness/governance_engineering/test_change_impact_cost_risk_portable.py': 'beaf65b8b4857d4e4544fa83cb9161182875e5df6119cace7b41c7fd537aad90',
  'harness/governance_engineering/test_change_intake_orchestration_portable.py': '232e9ad3dcce5713e1433efd76363ea9de8e59c320b25c17a6b860b54d36b8d8',
  'harness/governance_engineering/test_context_package.py': '16c429345cbe406b8aa61ca5d806ee4e8769a6dfbc6af7f7d3196768c8ebe004',
  'harness/governance_engineering/test_decision_capsule_structural_replay_candidate.py': '07cd3d547d3a7a9a3bb4d418b7e8370772c18399f1c8eb9a87131ba0f3322d4d',
  'harness/governance_engineering/test_evidence_claim_portable.py': '193b829b6a156824b279b47db68d9d483b85c8898c57de89188eff385cb95b6c',
  'harness/governance_engineering/test_go_package_dependency_graph_observation_producer.py': '94fdf38f1de677eb96d01ddc9ebb27f3fabb8e4d58cb7f79bdba8046abb98216',
  'harness/governance_engineering/test_kernel_decision_reference_candidate.py': '6aebbcd2a1a3f733e10bf0b0ee5aa8fc3125c3fd5ebd310c01f6b952595711b1',
  'harness/governance_engineering/test_kernel_operational_reference_candidate.py': '52baaabc2963b1d64ae35d4a7b779ccff8c5ac8b8ae0ff0f01b6d2ab0e496bf9',
  'harness/governance_engineering/test_knowledge_graph_curation_portable.py': '91a30b1702c36f7178f3a92517cff302fc295f5f91fc6f57558fc723614ab57d',
  'harness/governance_engineering/test_knowledge_update_proposal.py': '31e70e0a07a02e9a19b219d1466bd849d314be21fc45e3e65694a3937502f28f',
  'harness/governance_engineering/test_legacy_governance_read_import_candidate.py': 'c7a4a30e16631e45c1245499ed24a1f0facdd9b1782201daffbd04bf1403df78',
  'harness/governance_engineering/test_policy_authority_portable.py': '2e021098365d907a7bea0022c9b283fa1d8d1cbd2b072b9c8fea4b18840b2e87',
  'harness/governance_engineering/test_work_intent_candidate.py': '237473e27e4a60878919e3b129441f191866100230944b3fb9e5b69818edb45c',
  'harness/governance_engineering/work_intent_candidate.py': 'baa097e7295f21d6f077ea34c197e8e574b9cc26ea2d307f77650ddd92ac9592',
  'harness/governance_engineering_check.py': '18c8e4c29391d1c7a2951598c3987331a1daf01cded407d0c117fe78e2918574',
  'harness/test_governance_engineering_integration.py': '1d79cbfcf0e432430ca0d6b9d4f9227d8e350cf45d3d21598f6d797e2cff4537',
  'harness/test_governance_evolve_locator_integration.py': 'd4ae372c19d99bdb7e2591f3802abc8971d35189e92d13dc95a5cb81c16f75df',
  'harness/test_governance_local_command_observation_producer_integration.py': '7ec8b7b8033555f75ea6c046baa11fe5928931b4c99844ec73d9f9e566efdf95',
  'harness/test_local_go_package_impact_prescan_registry.py': '87b83f290b9a86609a82ac2bf7ddb8de2eea42daa542ae7dd69990513e5cda5e',
  'harness/governance_engineering/authorized_transaction_spec_unsigned_projection_candidate.py': 'd4fddeac316a42eda3a2b4bd4b1e70d7d34265c9e82cb8df92f3c60807e3897e',
  'harness/governance_engineering/test_authorized_transaction_spec_unsigned_projection_candidate.py': '25183b01b7595c2b3d6a5801d25eac3f4cb06e66892020cc9f46f03769418789',
  'harness/governance_engineering/proposal_bound_grant_request_candidate.py': 'e4770cf8fad7b71c2803a618aee9e1df23556948266bf90c71ef8a2f8540ad21',
  'harness/governance_engineering/test_proposal_bound_grant_request_candidate.py': 'fd3affb8c8c27160780db11a27e4c449ad57c003cfe6deee33fef4e5a41725d7',
});

export const REGISTRY_V43_ADDED_FILES = GRANT_REQUEST_SET_EXPECTED_FILES;
export const REGISTRY_V43_SHARED_OWNER_FILES =
  Object.freeze(Object.keys(REGISTRY_V42_OWNER_SHA256));

const V43_MARKERS = [
  'grant_request_set', 'grant-request-set', 'grantrequestsetcontract',
  'harness/grant_request_set_contract',
  'forge-core/internal/grantrequestsetcontract',
  'forge-core/internal/grantrequestsetcontract/',
  'ADR-0137', 'Registry v43', 'registry-v43', 'is_v43', REGISTRY_V43_POLICY_SHA256,
];

function sha256(bytes) {
  return createHash('sha256').update(bytes).digest('hex');
}

function hasV43Surface(text) {
  return V43_MARKERS.some((marker) => text.includes(marker))
    || /(?:^version: 43$|"version": 43|version"\) != 43|\["version"\], 43|policy\["version"\], 43|43, self\.policy\["version"\])/m.test(text);
}

export function discoveredRegistryV43OwnerFiles(sourceRoot) {
  const added = new Set(REGISTRY_V43_ADDED_FILES);
  const source = registryV43SourceProjection(sourceRoot);
  return source.files.filter((relative) =>
    !added.has(relative)
      && hasV43Surface(source.read(relative)));
}

function replaceRegistryVersionV42(text) {
  return text.replaceAll(REGISTRY_V43_POLICY_SHA256, REGISTRY_V42_POLICY_SHA256)
    .replaceAll('is_v43', 'is_v42')
    .replaceAll('Registry v43', 'Registry v42')
    .replaceAll('registry-v43', 'registry-v42')
    .replaceAll('version: 43\n', 'version: 42\n')
    .replaceAll('"version": 43', '"version": 42')
    .replaceAll('data.get("version") != 43', 'data.get("version") != 42')
    .replaceAll('data["version"], 43', 'data["version"], 42')
    .replaceAll('policy["version"], 43', 'policy["version"], 42')
    .replaceAll('self.policy["version"], 43', 'self.policy["version"], 42')
    .replaceAll('43, self.policy["version"]', '42, self.policy["version"]')
    .replaceAll('canonical v43 value', 'canonical v42 value');
}

function requireReplace(text, current, prior, label) {
  assert.equal(text.includes(current), true, `${label} v43 owner bytes drifted`);
  return text.replace(current, prior);
}

function projectPolicyV42(text) {
  let projected = text.replace(
    '_and_proposed_grant_request_set_v1_structural_aggregation_candidate_with_'
      + 'source_only_python_distribution_and_catalyst_repository_only_go_and_rust_parity',
    '',
  ).replace(
    /\ngrant_request_set_v1_candidate_contract:\n[\s\S]*?(?=\nchange_intake_orchestration_portable_validation:)/,
    '',
  ).replace(
    /\n  grant_request_set_v1_python:\n[\s\S]*?(?=\n  evidence_claim_portable_skill:)/,
    '',
  ).replace(/^  grant_request_set_v1_.*\n/gm, '')
    .replace(/^  - ADR-0136\/0137 .*\n/m, '');
  return replaceRegistryVersionV42(projected);
}

function projectActivationV42(text) {
  return replaceRegistryVersionV42(text.split('\n').filter((line) =>
    !line.startsWith('  grant_request_set_')).join('\n'));
}

function projectDetectorsV42(text) {
  const block = /\n  - id: governance\.grant_request_set_v1_candidate\n[\s\S]*$/;
  assert.match(text, block, 'v43 GrantRequestSet detector block drifted');
  return replaceRegistryVersionV42(text.replace(block, ''));
}

function projectDisciplinesV42(text) {
  let projected = text;
  for (const asset of [
    'docs/contracts/grant-request-set-v1.schema.json',
    'docs/contracts/fixtures/grant-request-set-v1.json',
    'harness/grant_request_set_contract_check.py',
    'docs/adr/ADR-0136-grant-request-set-proposal-bound-structural-aggregation-v1.md',
    'docs/adr/ADR-0137-grant-request-set-governance-registry-v43.md',
  ]) projected = requireReplace(projected, `, ${asset}`, '', `discipline ${asset}`);
  return replaceRegistryVersionV42(projected);
}

function projectArchitectureV42(text) {
  const block = /# 2026-11-19: ADR-0137 GrantRequestSet[^\n]*\n(?:#[^\n]*\n){5}/;
  assert.match(text, block, 'v43 architecture budget block drifted');
  let projected = requireReplace(text.replace(block, ''),
    '  max_files: 73       # actual 72 non-test harness/scaffold files + headroom 1',
    '  max_files: 70       # actual 69 non-test harness/scaffold files + headroom 1',
    'v43 architecture budget');
  projected = requireReplace(projected,
    '  max_importers: 43   # actual 41 (harness/scaffold); tests excluded — intentional innermost workflow carrier with two files of headroom.',
    '  max_importers: 39   # actual 37 (Go internal/asset); tests excluded — intentional innermost workflow carrier with two files of headroom.',
    'v43 architecture fan-in budget');
  return projected;
}

function projectAgentContractV42(text) {
  const block = /    "grant_request_set_v1_schema": \([\s\S]*?(?=    "governance_contract_skill":)/;
  assert.match(text, block, 'v43 Agent Engineering GrantRequestSet refs drifted');
  return replaceRegistryVersionV42(text.replace(block, ''));
}

function projectAgentSupportV42(text) {
  let projected = requireReplace(text,
    '        "forge-core/internal/grantrequestsetcontract",\n', '',
    'Agent Engineering GrantRequestSet Go inventory');
  projected = requireReplace(projected,
    '        "forge-runtime/crates/domain/src/grant_request_set_contract",\n', '',
    'Agent Engineering GrantRequestSet Rust inventory');
  return replaceRegistryVersionV42(projected);
}

function projectRegistryContractV42(text) {
  const current =
    '        "python_distribution_and_catalyst_repository_only_go_and_rust_parity_"\n'
      + '        "and_proposed_grant_request_set_v1_structural_aggregation_candidate_"\n'
      + '        "with_source_only_python_distribution_and_catalyst_repository_only_go_"\n'
      + '        "and_rust_parity"';
  const prior =
    '        "python_distribution_and_catalyst_repository_only_go_and_rust_parity"';
  const projected = requireReplace(text, current, prior,
    'Registry contract GrantRequestSet runtime binding').replace(
    '    "grant_request_set_v1_candidate_contract",\n', '',
  ).replace(
    /    "grant_request_set_v1_schema_sha256":\n[\s\S]*?        "docs\/adr\/ADR-0136-grant-request-set-proposal-bound-structural-aggregation-v1\.md",\n/,
    '',
  );
  return replaceRegistryVersionV42(projected);
}

function projectGovernanceCheckV42(text) {
  return replaceRegistryVersionV42(text.replace(
    /, grant_request_set_candidate as _request_set_candidate/,
    '',
  ).replace(', _request_set_candidate.integration_issues,', ','));
}

function projectDocumentationV42(relative, text) {
  if (relative === '.agent/AGENTS.md') {
    const block = /\nADR-0136\/0137 在 active Registry v43[^\n]*\n$/;
    assert.match(text, block, 'v43 root Agent paragraph drifted');
    return replaceRegistryVersionV42(text.replace(block, ''));
  }
  if (relative === '.agent/engineering/README.md') {
    const block = /\nADR-0136\/0137 advance the active policy to Registry v43[^\n]*\n$/;
    assert.match(text, block, 'v43 engineering README paragraph drifted');
    return replaceRegistryVersionV42(text.replace(block, ''));
  }
  if (relative === 'docs/design/ai-engineering-os/governance-contracts.md') {
    const block = /\n### ADR-0137[^\n]*\n[\s\S]*$/;
    assert.match(text, block, 'v43 governance documentation drifted');
    return replaceRegistryVersionV42(text.replace(block, ''));
  }
  return null;
}

function projectIntegrationTestV42(text) {
  const block = /\n    def test_grant_request_set_drift_reaches_main_governance_aggregator\(self\):\n[\s\S]*?(?=\n    def test_)/;
  assert.match(text, block, 'v43 GrantRequestSet integration test drifted');
  return replaceRegistryVersionV42(text.replace(block, ''));
}

function projectATSCandidateV42(text) {
  return replaceRegistryVersionV42(requireReplace(text,
    '    "harness/grant_request_set_contract/codec.py": (1, 0),\n', '',
    'v43 ATS downstream GrantRequestSet inventory'));
}

function projectProposalCandidateV42(text) {
  const snakePackage = ['grant', 'request', 'set', 'contract'].join('_');
  const compactPackage = ['grant', 'request', 'set', 'contract'].join('');
  const block =
    '    **{f"forge-core/internal/grantrequestsetcontract/{name}": (0, 1) for name in ("action.go", "entry.go", "model.go", "public_api_test.go", "relations_test.go")},\n'
      + `    **{f"forge-runtime/crates/domain/src/${snakePackage}/{name}": (1, 0) for name in ("action.rs", "model.rs", "relations.rs", "tests/relations.rs")},\n`
      + `    "harness/${snakePackage}/fixture.py": (3, 0), "harness/${snakePackage}/relations.py": (2, 0),\n`
      + `    "harness/${snakePackage}/shape.py": (1, 0), "harness/test_${snakePackage}.py": (2, 0),\n`
      + '    "harness/governance_engineering/grant_request_set_candidate.py": (1, 0),\n'
      + '    "harness/governance_engineering/test_grant_request_set_candidate.py": (1, 0),\n';
  let projected = requireReplace(text, block, '',
    'v43 proposal-bound downstream GrantRequestSet inventory');
  projected = requireReplace(projected,
    '        prefixes = (f"{GO_PACKAGE}/", f"{RUST_PACKAGE}/",\n'
      + `                    "forge-core/internal/${compactPackage}/", "forge-runtime/crates/domain/src/${snakePackage}/",\n`
      + '                    "harness/scaffold/")',
    '        prefixes = (f"{GO_PACKAGE}/", f"{RUST_PACKAGE}/", "harness/scaffold/")',
    'v43 proposal-bound scaffold parity exclusions');
  projected = requireReplace(projected,
    'def _mapping(value): return value if isinstance(value, dict) else {}',
    'def _mapping(value):\n    return value if isinstance(value, dict) else {}',
    'v43 proposal-bound compact mapping helper');
  const compactFlavor = `    if error or not isinstance(data, dict): return None
    flavor = data.get("repository_flavor")
    try: state_present = (repo_root / SCAFFOLD_STATE).lstat() is not None
    except FileNotFoundError: state_present = False
    except OSError: return None
    if flavor == CATALYST_REPOSITORY_FLAVOR and not state_present: return flavor
    if flavor == SCAFFOLDED_REPOSITORY_FLAVOR and state_present: return flavor`;
  const frozenFlavor = `    if error or not isinstance(data, dict):
        return None
    flavor = data.get("repository_flavor")
    try:
        (repo_root / SCAFFOLD_STATE).lstat()
        state_present = True
    except FileNotFoundError:
        state_present = False
    except OSError:
        return None
    if flavor == CATALYST_REPOSITORY_FLAVOR and not state_present:
        return flavor
    if flavor == SCAFFOLDED_REPOSITORY_FLAVOR and state_present:
        return flavor`;
  projected = requireReplace(projected, compactFlavor, frozenFlavor,
    'v43 proposal-bound compact repository flavor helper');
  return replaceRegistryVersionV42(projected);
}

function projectProposalTestV42(text) {
  const snakePackage = ['grant', 'request', 'set', 'contract'].join('_');
  const compactPackage = ['grant', 'request', 'set', 'contract'].join('');
  const current = '        excluded = (f"{GO_PACKAGE}/", f"{RUST_PACKAGE}/",\n'
    + `                    "forge-core/internal/${compactPackage}/",\n`
    + `                    "forge-runtime/crates/domain/src/${snakePackage}/",\n`
    + '                    "harness/scaffold/")';
  const prior =
    '        excluded = (f"{GO_PACKAGE}/", f"{RUST_PACKAGE}/", "harness/scaffold/")';
  return replaceRegistryVersionV42(requireReplace(text, current, prior,
    'v43 proposal-bound test scaffold parity exclusions'));
}

export function projectRegistryV42Owner(relative, text) {
  if (relative === POLICY) return projectPolicyV42(text);
  if (relative === '.agent/engineering/activation.yml') return projectActivationV42(text);
  if (relative === '.agent/engineering/detectors.yml') return projectDetectorsV42(text);
  if (relative === '.agent/engineering/disciplines.yml') return projectDisciplinesV42(text);
  if (relative === '.arch/rules.yaml') return projectArchitectureV42(text);
  if (relative === 'harness/agent_engineering/contract.py') return projectAgentContractV42(text);
  if (relative === 'harness/agent_engineering/support.py') return projectAgentSupportV42(text);
  if (relative === 'harness/governance_engineering/registry_contract.py') return projectRegistryContractV42(text);
  if (relative === 'harness/governance_engineering_check.py') return projectGovernanceCheckV42(text);
  if (relative === 'harness/test_governance_engineering_integration.py') return projectIntegrationTestV42(text);
  if (relative === 'harness/governance_engineering/authorized_transaction_spec_unsigned_projection_candidate.py') return projectATSCandidateV42(text);
  if (relative === 'harness/governance_engineering/proposal_bound_grant_request_candidate.py') return projectProposalCandidateV42(text);
  if (relative === 'harness/governance_engineering/test_proposal_bound_grant_request_candidate.py') return projectProposalTestV42(text);
  const documentation = projectDocumentationV42(relative, text);
  if (documentation !== null) return documentation;
  return replaceRegistryVersionV42(text);
}

export function seedRegistryV42Projection(target) {
  const policyPath = join(target, POLICY);
  if (sha256(readFileSync(policyPath)) === REGISTRY_V42_POLICY_SHA256) return;
  seedRegistryV43Projection(target);
  const statePath = join(target, SCAFFOLD_STATE_FILE);
  const state = JSON.parse(readFileSync(statePath, 'utf8'));
  const added = new Set(REGISTRY_V43_ADDED_FILES);
  writeFileSync(statePath, renderScaffoldState(
    state.copied.filter((relative) => !added.has(relative))));
  for (const relative of REGISTRY_V43_ADDED_FILES) {
    rmSync(join(target, relative), { force: true });
  }
  rmdirSync(join(target, PACKAGE));
  for (const relative of REGISTRY_V43_SHARED_OWNER_FILES) {
    const path = join(target, relative);
    const before = readFileSync(path, 'utf8');
    const after = projectRegistryV42Owner(relative, before);
    assert.notEqual(after, before, `v43 owner did not project to v42: ${relative}`);
    writeFileSync(path, after);
  }
}

export function assertRegistryV42Projection(target, sourceRoot) {
  assert.equal(REGISTRY_V43_ADDED_FILES.length, 16,
    'Registry v43 added ownership must remain exact16');
  assert.equal(REGISTRY_V43_SHARED_OWNER_FILES.length, 47,
    'Registry v43 shared owner closure must remain exact47');
  assert.deepEqual(discoveredRegistryV43OwnerFiles(sourceRoot).sort(),
    [...REGISTRY_V43_SHARED_OWNER_FILES].sort(),
  'Registry v43 owner inventory must remain explicit and closed');
  for (const relative of REGISTRY_V43_ADDED_FILES) assert.equal(
    existsSync(join(target, relative)), false,
    `v42 projection must not contain added path ${relative}`);
  const state = JSON.parse(readFileSync(join(target, SCAFFOLD_STATE_FILE), 'utf8'));
  assert.equal(state.version, 1, 'v42 projection must retain ledger v1');
  assert.equal(state.copied.some((relative) =>
    REGISTRY_V43_ADDED_FILES.includes(relative)), false,
  'v42 ledger must not claim a v43 added path');
  for (const relative of REGISTRY_V43_SHARED_OWNER_FILES) {
    const path = join(target, relative);
    assert.equal(sha256(readFileSync(path)), REGISTRY_V42_OWNER_SHA256[relative],
      `frozen Registry v42 owner bytes drifted: ${relative}`);
    const info = lstatSync(path);
    assert.equal(info.isFile(), true, `v42 owner must remain regular: ${relative}`);
    assert.equal(info.mode & 0o777,
      lstatSync(join(sourceRoot, relative)).mode & 0o777,
    `v42 owner mode drifted: ${relative}`);
    assert.equal(info.nlink, 1, `v42 owner link count drifted: ${relative}`);
  }
  const residual = REGISTRY_V43_SHARED_OWNER_FILES.filter((relative) =>
    relative !== '.arch/rules.yaml'
      && hasV43Surface(readFileSync(join(target, relative), 'utf8')));
  assert.deepEqual(residual, [], 'v42 projection must contain no v43 owner surface');
}
