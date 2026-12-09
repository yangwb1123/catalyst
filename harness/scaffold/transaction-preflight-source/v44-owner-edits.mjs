// Exact physical source edits for the test-only Registry v45 → v44 inverse.
// Each owner has [v44 SHA-256, v45 SHA-256, edits]. An edit supplies a byte
// offset in v45, a byte count to remove, and exact v44 bytes in Base64.
// Encoding preserves old source literally without adding live source references.
export const REGISTRY_V44_POLICY_SHA256 =
  'ffcf56677ab8be718df2e5c4f5e15e27abfc281d8aaea8e4ce09ef63ebb3d02c';

export const REGISTRY_V45_OWNER_EDITS = Object.freeze({
  ".agent/engineering/governance-contracts.yml": Object.freeze([
    'ffcf56677ab8be718df2e5c4f5e15e27abfc281d8aaea8e4ce09ef63ebb3d02c',
    '4fe471b6c8929277a69573913ab63902063801fff2d23dc9abcc3b1467804b3d',
    Object.freeze([
      Object.freeze([99, 2860,
        'cnVudGltZV9iaW5kaW5nOiBjcm9zc19sYW5ndWFnZV9jb2RlY19sb2NhbF9qb3VybmFsX3NlbWFudGljX3ZpZXdfYXRvbV9wcm9qZWN0aW9uX2NvbnRleHRfcGFja2FnZV9jYXBhYmlsaXR5X2dyYW50X2FwcHJvdmFsX3JlY29yZF90cmFuc2l0aW9uX3JlY2VpcHRfYW5kX2tub3dsZWRnZV91cGRhdGVfcHJvcG9zYWxfY29udHJhY3Rfb25seV9hdXRoZW50aWNhdGVkX2Jvb3RzdHJhcF9yZXBvX3JlYWRfZ3JhbnRfaXNzdWFuY2VfYXV0aGVudGljYXRlZF9ib290c3RyYXBfcmVwb19yZWFkX2V4ZWN1dGlvbl9hcnRpZmFjdF9jb21tYW5kX2V2b2x2ZV9sb2NhdG9yX2FkYXB0ZXJzX2xvY2FsX2dhdGVfY29tbWFuZF9ldm9sdmVfbG9jYXRvcl9hbmRfZ29fcGFja2FnZV9kZXBlbmRlbmN5X2dyYXBoX3Byb2R1Y2Vyc19zaGFkb3dfbG9jYWxfZ29fcGFja2FnZV9pbXBhY3RfcHJlc2Nhbl9ncmFwaF9zbmFwc2hvdF9wYXJ0aWFsX3Byb2plY3Rvcl9hbmRfcHJvcG9zZWRfYWRyX3YyX2NhcGFiaWxpdHlfcmVnaXN0cnlfZXhhY3RfcmVzb2x2ZXJfYW5kX3BsYW5uaW5nX2NhcGFiaWxpdHlfb3duZXJzaGlwX3Byb2plY3Rpb25fYW5kX3Byb2plY3Rfc291cmNlX3NuYXBzaG90X2V2YWx1YXRvcnNfd2l0aF9saW51eF9sb2NhbF9wcm9qZWN0X3NvdXJjZV9zbmFwc2hvdF9wcm9kdWNlcl9hbmRfcG9ydGFi' +
        'bGVfY29udGV4dF9lbmdpbmVlcmluZ19za2lsbF9hbmRfcG9ydGFibGVfZXZpZGVuY2VfY2xhaW1fdmFsaWRhdGlvbl9za2lsbF9hbmRfcG9ydGFibGVfcG9saWN5X2F1dGhvcml0eV9kZWNsYXJhdGlvbl9hc3Nlc3NtZW50X3NraWxsX2FuZF9wb3J0YWJsZV9hZHJfZ292ZXJuYW5jZV9wcm9wb3NlZF9kb2N1bWVudF92YWxpZGF0aW9uX3NraWxsX2FuZF9wb3J0YWJsZV9rbm93bGVkZ2VfZ3JhcGhfY3VyYXRpb25fcGFydGlhbF9wcm9qZWN0aW9uX3NraWxsX2FuZF9wb3J0YWJsZV9jaGFuZ2VfaW1wYWN0X2Nvc3Rfcmlza19sZXhpY2FsX3ByZXNjYW5fcHJvamVjdGlvbl9za2lsbF9hbmRfcHJvcG9zZWRfd29ya19pbnRlbnRfdjFfY2FuZGlkYXRlX2NvbnRyYWN0X3NvdXJjZV9kaXN0cmlidXRpb25fb25seV9hbmRfcHJvcG9zZWRfYXV0aGVudGljYXRlZF9hZHJfYXBwcm92YWxfdjFfc3RydWN0dXJhbF9wcmVyZXF1aXNpdGVfY2FuZGlkYXRlX3NvdXJjZV9kaXN0cmlidXRpb25fb25seV93aXRoX2NhdGFseXN0X3JlcG9zaXRvcnlfb25seV9nb19hdXRob3JpdHlfZXZpZGVuY2VfYW5kX3Byb3Bvc2VkX2F1dGhlbnRpY2F0ZWRfYWRyX2xpZmVjeWNsZV92MV9zdHJ1Y3R1cmFsX2NhbmRpZGF0ZV9zb3VyY2VfZGlzdHJpYnV0aW9uX29ubHlfd2l0aF9jYXRhbHlzdF9yZXBvc2l0b3J5X29ubHlf' +
        'YXV0aGVudGljYXRlZF9hZHJfbGlmZWN5Y2xlX3YxX2dvX2F1dGhvcml0eV9ldmlkZW5jZV9hbmRfc291cmNlX29ubHlfZ292ZXJuYW5jZV9kaXN0cmlidXRpb25fYW5kX3Byb3Bvc2VkX2xlZ2FjeV9nb3Zlcm5hbmNlX3JlYWRfaW1wb3J0X3YxX3VudmVyaWZpZWRfcmVhZF9vbmx5X2NhbmRpZGF0ZV93aXRoX3NvdXJjZV9vbmx5X3B5dGhvbl9kaXN0cmlidXRpb25fYW5kX2NhdGFseXN0X3JlcG9zaXRvcnlfb25seV9nb19wYXJpdHlfYW5kX3Byb3Bvc2VkX2tlcm5lbF9vcGVyYXRpb25hbF9yZWZlcmVuY2VfY29yZV92MV9zdHJ1Y3R1cmFsX2NhbmRpZGF0ZV93aXRoX3NvdXJjZV9vbmx5X3B5dGhvbl9kaXN0cmlidXRpb25fYW5kX2NhdGFseXN0X3JlcG9zaXRvcnlfb25seV9nb19hbmRfcnVzdF9wYXJpdHlfYW5kX3Byb3Bvc2VkX2tlcm5lbF9kZWNpc2lvbl9yZWZlcmVuY2VfY29yZV92MV9zdHJ1Y3R1cmFsX2NhbmRpZGF0ZV93aXRoX3NvdXJjZV9vbmx5X3B5dGhvbl9kaXN0cmlidXRpb25fYW5kX2NhdGFseXN0X3JlcG9zaXRvcnlfb25seV9nb19hbmRfcnVzdF9wYXJpdHlfYW5kX3Byb3Bvc2VkX2RlY2lzaW9uX2NhcHN1bGVfc3RydWN0dXJhbF9yZXBsYXlfY29yZV92MV9zdHJ1Y3R1cmFsX2NhbmRpZGF0ZV93aXRoX3NvdXJjZV9vbmx5X3B5dGhvbl9kaXN0cmlidXRpb25fYW5kX2Nh' +
        'dGFseXN0X3JlcG9zaXRvcnlfb25seV9nb19hbmRfcnVzdF9wYXJpdHlfYW5kX3BvcnRhYmxlX2NoYW5nZV9pbnRha2Vfb3JjaGVzdHJhdGlvbl9leGFjdF93b3JrX2ludGVudF92MV92YWxpZGF0aW9uX3NraWxsX2FuZF9wcm9wb3NlZF9hdXRob3JpemVkX3RyYW5zYWN0aW9uX3NwZWNfdW5zaWduZWRfcHJvamVjdGlvbl92MV9zdHJ1Y3R1cmFsX2NhbmRpZGF0ZV93aXRoX3NvdXJjZV9vbmx5X3B5dGhvbl9kaXN0cmlidXRpb25fYW5kX2NhdGFseXN0X3JlcG9zaXRvcnlfb25seV9nb19hbmRfcnVzdF9wYXJpdHlfYW5kX3Byb3Bvc2VkX3Byb3Bvc2FsX2JvdW5kX2dyYW50X3JlcXVlc3RfdjFfc3RydWN0dXJhbF9iaW5kaW5nX2NhbmRpZGF0ZV93aXRoX3NvdXJjZV9vbmx5X3B5dGhvbl9kaXN0cmlidXRpb25fYW5kX2NhdGFseXN0X3JlcG9zaXRvcnlfb25seV9nb19hbmRfcnVzdF9wYXJpdHlfYW5kX3Byb3Bvc2VkX2dyYW50X3JlcXVlc3Rfc2V0X3YxX3N0cnVjdHVyYWxfYWdncmVnYXRpb25fY2FuZGlkYXRlX3dpdGhfc291cmNlX29ubHlfcHl0aG9uX2Rpc3RyaWJ1dGlvbl9hbmRfY2F0YWx5c3RfcmVwb3NpdG9yeV9vbmx5X2dvX2FuZF9ydXN0X3Bhcml0eV9hbmRfcHJvcG9zZWRfcGxhbm5pbmdfY2FwYWJpbGl0eV9vd25lcl9wYXJ0aWFsX2dyYXBoX3NuYXBzaG90X3YxX2NhbmRpZGF0' +
        'ZV93aXRoX3NvdXJjZV9vbmx5X3B5dGhvbl9kaXN0cmlidXRpb25fYW5kX2NhdGFseXN0X3JlcG9zaXRvcnlfb25seV9nb19wYXJpdHkK']),
      Object.freeze([2977, 12, 'dmVyc2lvbjogNDQK']),
      Object.freeze([136611, 1354, '']),
      Object.freeze([158687, 351, '']),
      Object.freeze([181520, 351, '']),
    ]),
  ]),
  "harness/agent_engineering/support.py": Object.freeze([
    '44497461e7f9df5418f5e552ff353d5994906bb14adeda261f100bacf48cb3d4',
    'a97c0e884270d6db9793a2b3dd9d0a036576c87470950c75fd24831b1ff6e0df',
    Object.freeze([
      Object.freeze([423, 115, '']),
      Object.freeze([2678, 29, '']),
    ]),
  ]),
  "harness/evolve_locator_observation_producer/test_governance.py": Object.freeze([
    '9825359b797e9f05ddfa66004c20228349013adf0da468f8bcf425a1a7cd3eaf',
    '4f843b976a0ca5c5e65876acc26c80f8fa2696091fe526c703d456ce14411926',
    Object.freeze([
      Object.freeze([271, 76, '']),
      Object.freeze([1014, 67, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKGRhdGFbInZlcnNpb24iXSwgNDQpCg==']),
    ]),
  ]),
  "harness/governance_engineering/authenticated_adr_approval_candidate.py": Object.freeze([
    '12e882934c25f6cbbf7eedc2615ad0f6f8ed337a61f021314f6657560c895b60',
    '05d59579da5453b10800774957519bb168ae9c392c609a24849c716a3636e2cd',
    Object.freeze([
      Object.freeze([146, 76, '']),
      Object.freeze([8723, 171, 'ICAgIGlmIGRhdGEuZ2V0KCJ2ZXJzaW9uIikgIT0gNDQ6CiAgICAgICAgaXNzdWVzLmFwcGVuZChmIntwYXRofTogYXV0aGVudGljYXRlZCBBRFIgYXBwcm92YWwgY2FuZGlkYXRlIHJlcXVpcmVzIFJlZ2lzdHJ5IHY0NCIpCg==']),
    ]),
  ]),
  "harness/governance_engineering/authenticated_adr_lifecycle_authority_evidence.py": Object.freeze([
    '4abb20fc9fd69c16d05615e60ff63b38366c84fe5e159f851e5bcad1cda9a4b6',
    'a43b462b4c87474344b8e9c1d95b08a3dab250f0a566cda03d4731745a447353',
    Object.freeze([
      Object.freeze([162, 76, '']),
      Object.freeze([8995, 163, 'ICAgIGlmIGRhdGEuZ2V0KCJ2ZXJzaW9uIikgIT0gNDQ6CiAgICAgICAgaXNzdWVzLmFwcGVuZChmIntwYXRofTogbGlmZWN5Y2xlIGF1dGhvcml0eSBldmlkZW5jZSByZXF1aXJlcyBSZWdpc3RyeSB2NDQiKQo=']),
    ]),
  ]),
  "harness/governance_engineering/authenticated_adr_lifecycle_candidate.py": Object.freeze([
    '6a1ad0243659a07b113afd39b4116752e8d811170aa8e940e5ec051b1766698a',
    'c57a7f5024d0ea2d34af470265204a9ad6e3bee6204a163d91c0532191ee57f1',
    Object.freeze([
      Object.freeze([157, 76, '']),
      Object.freeze([14174, 154, 'ICAgIGlmIGRhdGEuZ2V0KCJ2ZXJzaW9uIikgIT0gNDQ6CiAgICAgICAgaXNzdWVzLmFwcGVuZChmIntwYXRofTogbGlmZWN5Y2xlIGNhbmRpZGF0ZSByZXF1aXJlcyBSZWdpc3RyeSB2NDQiKQo=']),
    ]),
  ]),
  "harness/governance_engineering/authorized_transaction_spec_unsigned_projection_candidate.py": Object.freeze([
    '39205f32dcf2e40c465c4d9e8745ce04bd2722afd0e602f0dc4dc9a5c6dc46de',
    'b2c3b60908f34911a073e8514a76f94f4ef668d1a0dbf10eb3f0b86b8176c866',
    Object.freeze([
      Object.freeze([151, 76, '']),
      Object.freeze([18385, 149, 'ICAgIGlmIGRhdGEuZ2V0KCJ2ZXJzaW9uIikgIT0gNDQ6IGlzc3Vlcy5hcHBlbmQoZiJ7cGF0aH06IHVuc2lnbmVkIEFUUyBjYW5kaWRhdGUgcmVxdWlyZXMgUmVnaXN0cnkgdjQ0IikK']),
      Object.freeze([23351, 68, 'ZGVmIHJ1bnRpbWVfcmVmZXJlbmNlX2lzc3VlcyhyZXBvX3Jvb3QpOgo=']),
      Object.freeze([23466, 90, 'ICAgIGlmIF9yZXBvc2l0b3J5X2ZsYXZvcihyZXBvX3Jvb3QpID09IFNDQUZGT0xERURfUkVQT1NJVE9SWV9GTEFWT1I6Cg==']),
      Object.freeze([23978, 635, 'ICAgIHJldHVybiBzb3VyY2VfcmVmZXJlbmNlX2Nsb3N1cmVfaXNzdWVzKHJlcG9fcm9vdCwgUlVOVElNRV9SRUZFUkVOQ0VfVE9LRU5TLAogICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgYWxsb3dlZCwgInVuc2lnbmVkIEFUUyIpCg==']),
      Object.freeze([31252, 86, 'ZGVmIGludGVncmF0aW9uX2lzc3VlcyhkYXRhLCBwYXRoLCByZXBvX3Jvb3QsIGFnZW50X3Jvb3QpOgo=']),
      Object.freeze([31565, 129, 'ICAgICAgICAgICAgcnVudGltZV9yZWZlcmVuY2VfaXNzdWVzKHJlcG9fcm9vdCkgKyBkZXRlY3Rvcl9pc3N1ZXMoYWdlbnRfcm9vdCkgKwo=']),
    ]),
  ]),
  "harness/governance_engineering/change_intake_orchestration_portable.py": Object.freeze([
    '02335c938f119a9a45a0a11631b826f9007fb61fb136ddc0a13569daa3c21cea',
    'ecde6a24bc21c61d665990cfefb5c76c7db497bcbc3bb64795a17fe2b3376904',
    Object.freeze([
      Object.freeze([307, 76, '']),
      Object.freeze([7475, 157, 'ICAgIGlmIGRhdGEuZ2V0KCJ2ZXJzaW9uIikgIT0gNDQ6CiAgICAgICAgaXNzdWVzLmFwcGVuZChmIntwYXRofTogcG9ydGFibGUgQ2hhbmdlIEludGFrZSByZXF1aXJlcyBSZWdpc3RyeSB2NDQiKQo=']),
    ]),
  ]),
  "harness/governance_engineering/decision_capsule_structural_replay_candidate.py": Object.freeze([
    '1629fa277aa66d39ef38c8778fcdf00ed32de9f57427492eb7f2c21ff2a251c7',
    'ef907174b527dced1e69bd83853fac130b592d94e2bb9721f8e244ea63123ee8',
    Object.freeze([
      Object.freeze([151, 76, '']),
      Object.freeze([17231, 161, 'ICAgIGlmIGRhdGEuZ2V0KCJ2ZXJzaW9uIikgIT0gNDQ6CiAgICAgICAgaXNzdWVzLmFwcGVuZChmIntwYXRofTogRGVjaXNpb24gQ2Fwc3VsZSBjYW5kaWRhdGUgcmVxdWlyZXMgUmVnaXN0cnkgdjQ0IikK']),
    ]),
  ]),
  "harness/governance_engineering/grant_request_set_candidate.py": Object.freeze([
    '20db7718dfdfe771c8d79866ff4282c08db08154331265f1b045b33c50e45efb',
    'b26282cf35218f7cccdd12322445331490f287c2086750365808b4a199d47589',
    Object.freeze([
      Object.freeze([137, 76, '']),
      Object.freeze([17679, 152, 'ICAgIGlmIGRhdGEuZ2V0KCJ2ZXJzaW9uIikgIT0gNDQ6IGlzc3Vlcy5hcHBlbmQoZiJ7cGF0aH06IEdyYW50UmVxdWVzdFNldCBjYW5kaWRhdGUgcmVxdWlyZXMgUmVnaXN0cnkgdjQ0IikK']),
    ]),
  ]),
  "harness/governance_engineering/kernel_decision_reference_candidate.py": Object.freeze([
    '9cf635505cc65f954f9a325d06a70db12d527311bfa9eb784028abe83ef1e292',
    'd2aabf2400c35076ce40dad72166e497c66277734d73b20d8384b767abf6eb7d',
    Object.freeze([
      Object.freeze([155, 76, '']),
      Object.freeze([13086, 160, 'ICAgIGlmIGRhdGEuZ2V0KCJ2ZXJzaW9uIikgIT0gNDQ6CiAgICAgICAgaXNzdWVzLmFwcGVuZChmIntwYXRofTogS2VybmVsIGRlY2lzaW9uIGNhbmRpZGF0ZSByZXF1aXJlcyBSZWdpc3RyeSB2NDQiKQo=']),
    ]),
  ]),
  "harness/governance_engineering/kernel_operational_reference_candidate.py": Object.freeze([
    'ef83c718e9713e4e4eafb2397477187d5f483c39d34cb0478b8b6982d0c56423',
    '21e861d3d88b4f49a663b37553a149a798cd6545476115f5f6d264aeaa372726',
    Object.freeze([
      Object.freeze([71, 0, 'Cg==']),
      Object.freeze([157, 76, '']),
      Object.freeze([13075, 163, 'ICAgIGlmIGRhdGEuZ2V0KCJ2ZXJzaW9uIikgIT0gNDQ6CiAgICAgICAgaXNzdWVzLmFwcGVuZChmIntwYXRofTogS2VybmVsIG9wZXJhdGlvbmFsIGNhbmRpZGF0ZSByZXF1aXJlcyBSZWdpc3RyeSB2NDQiKQo=']),
    ]),
  ]),
  "harness/governance_engineering/legacy_governance_read_import_candidate.py": Object.freeze([
    '606bb3b7decb2a2910d4b05c540e35e998825ddc674f5bdd1cf7e8d3662ed464',
    '630fd3fc2922aed6208387eff95ce8c9419d009f7d23faadf68c928f3da292af',
    Object.freeze([
      Object.freeze([158, 76, '']),
      Object.freeze([11654, 153, 'ICAgIGlmIGRhdGEuZ2V0KCJ2ZXJzaW9uIikgIT0gNDQ6CiAgICAgICAgaXNzdWVzLmFwcGVuZChmIntwYXRofTogbGVnYWN5IHJlYWQgaW1wb3J0IHJlcXVpcmVzIFJlZ2lzdHJ5IHY0NCIpCg==']),
    ]),
  ]),
  "harness/governance_engineering/planning_capability_owner_graph_snapshot_candidate.py": Object.freeze([
    'f074dde039507ec767df2b79f08029740d4844151d25750e2aabe525e78f2053',
    '55d262769bc37f97840e2f2067ec941687a92ad29d6c770fbf1e11e546e5a6ab',
    Object.freeze([
      Object.freeze([83, 0, 'Cg==']),
      Object.freeze([190, 76, '']),
      Object.freeze([15940, 201, 'ICAgIGlmIHR5cGUoZGF0YS5nZXQoInZlcnNpb24iKSkgaXMgbm90IGludCBvciBkYXRhWyJ2ZXJzaW9uIl0gIT0gNDQ6CiAgICAgICAgaXNzdWVzLmFwcGVuZChmIntwYXRofTogcGxhbm5pbmcgb3duZXIgZ3JhcGggY2FuZGlkYXRlIHJlcXVpcmVzIFJlZ2lzdHJ5IHY0NCIpCg==']),
    ]),
  ]),
  "harness/governance_engineering/proposal_bound_grant_request_candidate.py": Object.freeze([
    'e8b18c8e7010fba0c90dd0177b224973df20fe2dc2a02c23fbb0897c3107cf5d',
    '8476d5fa814324a74425c9ac7898c8fbbf3926ae3bc9d061f6ce55389f1a2c7d',
    Object.freeze([
      Object.freeze([105, 0, 'Cg==']),
      Object.freeze([144, 76, 'Cg==']),
      Object.freeze([15489, 0, 'Cg==']),
      Object.freeze([16020, 0, 'Cg==']),
      Object.freeze([17502, 0, 'Cg==']),
      Object.freeze([17551, 172, 'ICAgIGlmIGRhdGEuZ2V0KCJ2ZXJzaW9uIikgIT0gNDQ6CiAgICAgICAgaXNzdWVzLmFwcGVuZChmIntwYXRofTogcHJvcG9zYWwtYm91bmQgR3JhbnRSZXF1ZXN0IGNhbmRpZGF0ZSByZXF1aXJlcyBSZWdpc3RyeSB2NDQiKQo=']),
      Object.freeze([19053, 0, 'Cg==']),
      Object.freeze([19890, 0, 'Cg==']),
      Object.freeze([21169, 0, 'Cg==']),
      Object.freeze([21437, 0, 'Cg==']),
      Object.freeze([22937, 68, 'ZGVmIHJ1bnRpbWVfcmVmZXJlbmNlX2lzc3VlcyhyZXBvX3Jvb3QpOgo=']),
      Object.freeze([23052, 90, 'ICAgIGlmIF9yZXBvc2l0b3J5X2ZsYXZvcihyZXBvX3Jvb3QpID09IFNDQUZGT0xERURfUkVQT1NJVE9SWV9GTEFWT1I6Cg==']),
      Object.freeze([23523, 591, 'ICAgIHJldHVybiBzb3VyY2VfcmVmZXJlbmNlX2Nsb3N1cmVfaXNzdWVzKHJlcG9fcm9vdCwgUlVOVElNRV9SRUZFUkVOQ0VfVE9LRU5TLAogICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgYWxsb3dlZCwgInByb3Bvc2FsIGJpbmRpbmciKQo=']),
      Object.freeze([29036, 0, 'Cg==']),
      Object.freeze([29621, 0, 'Cg==']),
      Object.freeze([30755, 86, 'ZGVmIGludGVncmF0aW9uX2lzc3VlcyhkYXRhLCBwYXRoLCByZXBvX3Jvb3QsIGFnZW50X3Jvb3QpOgo=']),
      Object.freeze([31066, 129, 'ICAgICAgICAgICAgKyBydW50aW1lX3JlZmVyZW5jZV9pc3N1ZXMocmVwb19yb290KSArIGRldGVjdG9yX2lzc3VlcyhhZ2VudF9yb290KQo=']),
    ]),
  ]),
  "harness/governance_engineering/registry_contract.py": Object.freeze([
    '0019053b227ae9e6e8122b4642f45ed97d96d0cb68ccf2d1ae195788103ab276',
    '412f52b61c881ea2e3c74fadc64d8c121dca04f13438bc892e90212768e3bcc9',
    Object.freeze([
      Object.freeze([384, 215, 'Cg==']),
      Object.freeze([656, 37, 'UE9MSUNZX1NIQTI1NiA9ICJmZmNmNTY2NzdhYjhiZTcxOGRmMmU1YzRmNWUxNWUyN2FiZmMyODFkOGFhZWE4ZTRjZTA5ZWY2M2ViYjNkMDJjIgo=']),
      Object.freeze([1094, 63, 'ICAgICAgICAiYXJ0aWZhY3RfY29tbWFuZF8iCiAgICAgICAgImV2b2x2ZV9sb2NhdG9yX2FkYXB0ZXJzX2xvY2FsX2dhdGVfIgo=']),
      Object.freeze([3991, 82, 'ICAgICksCiAgICAidmVyc2lvbiI6IDQ0LAo=']),
      Object.freeze([6139, 77, 'ICAgICJjaGFuZ2VfaW50YWtlX29yY2hlc3RyYXRpb25fcG9ydGFibGVfdmFsaWRhdGlvbiIsCg==']),
      Object.freeze([18132, 56, 'ICAgICoqT1dORVJfR1JBUEhfUElOX1RBUkdFVFMsCg==']),
    ]),
  ]),
  "harness/governance_engineering/test_adr_governance_portable.py": Object.freeze([
    '8f3ab2888bd6767285e6ac05afcd329f8aebcdb0f84301cfef4b2d16acdff303',
    '79bf9740bafcfb3d6e44ed2e2a87b55dc8b42323660d446dedfcc9a6f77e14a4',
    Object.freeze([
      Object.freeze([284, 76, '']),
      Object.freeze([1408, 74, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKHNlbGYucG9saWN5WyJ2ZXJzaW9uIl0sIDQ0KQo=']),
    ]),
  ]),
  "harness/governance_engineering/test_authenticated_adr_approval_candidate.py": Object.freeze([
    '1777131dfca84762371a07efa66f33fdf75c35effcc18ae805941089c8850330',
    '7e9566c402d355b4d4b7a40a619dfdf19cade421e3bec510541c67644ca5981b',
    Object.freeze([
      Object.freeze([446, 76, '']),
      Object.freeze([1737, 74, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKHNlbGYucG9saWN5WyJ2ZXJzaW9uIl0sIDQ0KQo=']),
    ]),
  ]),
  "harness/governance_engineering/test_authenticated_adr_lifecycle_authority_evidence.py": Object.freeze([
    '89870597b9b63beec7eb288c77bab4f4b2043689e1ffb2dbb5894789916be6d0',
    '291bb0320101ee26cf8eac00303c7db34d1e34d6c88f374386c293bde3453ffb',
    Object.freeze([
      Object.freeze([390, 76, '']),
      Object.freeze([1514, 74, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKHNlbGYucG9saWN5WyJ2ZXJzaW9uIl0sIDQ0KQo=']),
    ]),
  ]),
  "harness/governance_engineering/test_authenticated_adr_lifecycle_candidate.py": Object.freeze([
    '50c005f630b4656b1651d0221969741c9f567aa44c1205dea85883a82f02ff34',
    'cd34fbf98aff77524381b2c6cae06941417d363c287c422d0b741db853c49dc1',
    Object.freeze([
      Object.freeze([475, 76, '']),
      Object.freeze([1891, 74, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKHNlbGYucG9saWN5WyJ2ZXJzaW9uIl0sIDQ0KQo=']),
    ]),
  ]),
  "harness/governance_engineering/test_authorized_transaction_spec_unsigned_projection_candidate.py": Object.freeze([
    '949551973f66f70a1cd4923211365dce9ad2c7664d8335611d956797b5b22b0e',
    '447864bbe3fcb6f2a12ad8a46955f6aa7d559b4cb32999debb568cbc9633a55b',
    Object.freeze([
      Object.freeze([335, 156, '']),
      Object.freeze([1689, 74, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKDQ0LCBzZWxmLnBvbGljeVsidmVyc2lvbiJdKQo=']),
      Object.freeze([10410, 324, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKFtdLCBpbnRlZ3JhdGlvbl9pc3N1ZXMoCiAgICAgICAgICAgIHNlbGYucG9saWN5LCBzZWxmLnBvbGljeV9wYXRoLCBzZWxmLnJlcG8sIHNlbGYuYWdlbnQpKQo=']),
    ]),
  ]),
  "harness/governance_engineering/test_change_impact_cost_risk_portable.py": Object.freeze([
    'cdd68c22b52da699567a11dfdedd1e4235ca8d5607cc6a532c0ec9eeb0d062af',
    'fa3447d466b8f47cf19217201761d79183932a56058b0de35fffbcdbca8f46a7',
    Object.freeze([
      Object.freeze([286, 76, '']),
      Object.freeze([1617, 74, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKHNlbGYucG9saWN5WyJ2ZXJzaW9uIl0sIDQ0KQo=']),
    ]),
  ]),
  "harness/governance_engineering/test_change_intake_orchestration_portable.py": Object.freeze([
    '1978c313c1fa710b575c753aaf69d04ff57e9a82ba1881cbdd19679f2dff4a9e',
    '56495729b5800b2e3f4c1f20b72a705bd5d3929297a282d0ad022cb968ad68ab',
    Object.freeze([
      Object.freeze([313, 76, '']),
      Object.freeze([1485, 74, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKHNlbGYucG9saWN5WyJ2ZXJzaW9uIl0sIDQ0KQo=']),
    ]),
  ]),
  "harness/governance_engineering/test_context_package.py": Object.freeze([
    '53fdbe438162b50b2f6d8bb4a531bacb77f4f6019bbf4f44764892fac71389b3',
    '84651ab642aefcab278ec9aeccf674daaff066823dac4ecb0e369b53ee589e48',
    Object.freeze([
      Object.freeze([321, 76, '']),
      Object.freeze([4188, 69, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKHBvbGljeVsidmVyc2lvbiJdLCA0NCkK']),
    ]),
  ]),
  "harness/governance_engineering/test_decision_capsule_structural_replay_candidate.py": Object.freeze([
    '6096b69b6033e70d6dd582c6f7dc0efed7111935810ba2309660f53ac7c2eda0',
    '50856214eb7fd62a8c19326e4465cf4b8d3f0a1a0da695ee90540de880a35aab',
    Object.freeze([
      Object.freeze([400, 76, '']),
      Object.freeze([1762, 74, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKDQ0LCBzZWxmLnBvbGljeVsidmVyc2lvbiJdKQo=']),
    ]),
  ]),
  "harness/governance_engineering/test_evidence_claim_portable.py": Object.freeze([
    '0851c614aed263d0350b3798260d29175c51d8c9e8642ca3ee1aa3820963ff13',
    '3167d51b15d40f49994cd023109d816f8138c6e302e267c7aa3057c5253731d9',
    Object.freeze([
      Object.freeze([299, 76, '']),
      Object.freeze([1237, 74, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKHNlbGYucG9saWN5WyJ2ZXJzaW9uIl0sIDQ0KQo=']),
    ]),
  ]),
  "harness/governance_engineering/test_go_package_dependency_graph_observation_producer.py": Object.freeze([
    'b01d09792b1220dbd5782030d0f4c2ce54bb320ba3c7abe26c6868ea8f185705',
    'e16618139510bba4ea2bf46b45d04dd07bfcabb169cd658fe63bd93f4b9941f3',
    Object.freeze([
      Object.freeze([321, 76, '']),
      Object.freeze([1077, 67, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKGRhdGFbInZlcnNpb24iXSwgNDQpCg==']),
    ]),
  ]),
  "harness/governance_engineering/test_grant_request_set_candidate.py": Object.freeze([
    '83c7b423bb3ee98abf8f9022f18f95f7dbd93ad6d5b3a24f2fda448792c35f54',
    '037fc9af34c6e0e14ed5018b00fd4b01893590a5e7f215d19c0b2485eb9905e3',
    Object.freeze([
      Object.freeze([332, 76, '']),
      Object.freeze([1642, 74, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKDQ0LCBzZWxmLnBvbGljeVsidmVyc2lvbiJdKQo=']),
    ]),
  ]),
  "harness/governance_engineering/test_kernel_decision_reference_candidate.py": Object.freeze([
    '2bce2061c419e683c140938defe1094d40fde17fcf13d4edf844606037346bbf',
    '52dc4538b74e76a98360acc40fc10b81cb12b21f940170966d9d346ef851d37a',
    Object.freeze([
      Object.freeze([334, 76, '']),
      Object.freeze([1535, 74, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKDQ0LCBzZWxmLnBvbGljeVsidmVyc2lvbiJdKQo=']),
    ]),
  ]),
  "harness/governance_engineering/test_kernel_operational_reference_candidate.py": Object.freeze([
    '4d39b5b3734bdac16224a014231de67cc0ced79e024f089556bc426d1cefbd6f',
    '8be1b6f4822a21be7c5932670bdf1aa4911a01c504c2ec52c8be94eebc25549b',
    Object.freeze([
      Object.freeze([337, 76, '']),
      Object.freeze([1546, 74, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKDQ0LCBzZWxmLnBvbGljeVsidmVyc2lvbiJdKQo=']),
    ]),
  ]),
  "harness/governance_engineering/test_knowledge_graph_curation_portable.py": Object.freeze([
    'd963693bc5b1d1bc1b2dcad70da7f75888dbb881b84b148351ac8ea8481b6e61',
    '267e312f049dff1cbc26f81feb9441007b35965ac3104fc9ab5d97012864e08f',
    Object.freeze([
      Object.freeze([283, 76, '']),
      Object.freeze([1461, 74, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKHNlbGYucG9saWN5WyJ2ZXJzaW9uIl0sIDQ0KQo=']),
    ]),
  ]),
  "harness/governance_engineering/test_knowledge_update_proposal.py": Object.freeze([
    '610b9d327258d29915c91cfced85cacb242c6f40070c036e34e81783d2d20560',
    'fab5cf86bea46ba24b1511b258b510f3e95b6994bbf672ba53cb69c630bad46b',
    Object.freeze([
      Object.freeze([336, 76, '']),
      Object.freeze([991, 67, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKGRhdGFbInZlcnNpb24iXSwgNDQpCg==']),
    ]),
  ]),
  "harness/governance_engineering/test_legacy_governance_read_import_candidate.py": Object.freeze([
    '3202923a2c5e0a70fb248161b45dd8deafabfb8ef3f11baf6706b3395abda2e9',
    'd84bff9350011af864975ce3c00d0156467a0851c2cb333b9f7fff3c94f238dd',
    Object.freeze([
      Object.freeze([344, 76, '']),
      Object.freeze([1436, 74, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKDQ0LCBzZWxmLnBvbGljeVsidmVyc2lvbiJdKQo=']),
    ]),
  ]),
  "harness/governance_engineering/test_planning_capability_owner_graph_snapshot_candidate.py": Object.freeze([
    '6b79ab6b4b3cbb1a49c1c69fc40988fa67bebda9c4623ddf2af58b60fa98033a',
    '752c4208d4a70a88f118739286edc2173f2ef17d65473ade267844fca13aff59',
    Object.freeze([
      Object.freeze([319, 76, '']),
      Object.freeze([2094, 74, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKDQ0LCBzZWxmLnBvbGljeVsidmVyc2lvbiJdKQo=']),
    ]),
  ]),
  "harness/governance_engineering/test_policy_authority_portable.py": Object.freeze([
    '4ffe313fa2fdc1990c6b5bef304b5f2772c1109447978c20754213dae93c3cec',
    '9bb3ba531bf316a7eeb3ee4237233596031911050960202718fa2edbd65fa970',
    Object.freeze([
      Object.freeze([287, 76, '']),
      Object.freeze([1134, 74, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKHNlbGYucG9saWN5WyJ2ZXJzaW9uIl0sIDQ0KQo=']),
    ]),
  ]),
  "harness/governance_engineering/test_proposal_bound_grant_request_candidate.py": Object.freeze([
    'a62a76bf574554b7417df6ff6b231f03d5c1536ecbe8a819eff0dc09c6c3a75a',
    '114250b06b6b30fd535f6e6f478125ac6817b7305e6c7f21201ce455fdb1d20b',
    Object.freeze([
      Object.freeze([341, 272, '']),
      Object.freeze([1770, 74, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKDQ0LCBzZWxmLnBvbGljeVsidmVyc2lvbiJdKQo=']),
      Object.freeze([11754, 394, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKFtdLCBpbnRlZ3JhdGlvbl9pc3N1ZXMoCiAgICAgICAgICAgIHNlbGYucG9saWN5LCBzZWxmLnBvbGljeV9wYXRoLCBzZWxmLnJlcG8sIHNlbGYuYWdlbnQpKQo=']),
      Object.freeze([13614, 3192, '']),
    ]),
  ]),
  "harness/governance_engineering/test_work_intent_candidate.py": Object.freeze([
    '7d628606080a8a64b3e622affdc926665c88c5ca08284a5e368acd0c016b20ce',
    '1b353f0b96da3b7877ac87e0ecb7cfdb12b560f85faa0fbe4bd1873e1be76675',
    Object.freeze([
      Object.freeze([431, 76, '']),
      Object.freeze([1696, 74, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKHNlbGYucG9saWN5WyJ2ZXJzaW9uIl0sIDQ0KQo=']),
    ]),
  ]),
  "harness/governance_engineering/work_intent_candidate.py": Object.freeze([
    'a7de51b666ade42edcc6b018a709a6017979fbfabc46a5cf6e7697282139469e',
    '4a4c2291fd9aa5c5827872d96c0dff0a1937e85daec281b64372d7d39d8adad8',
    Object.freeze([
      Object.freeze([130, 76, '']),
      Object.freeze([6446, 155, 'ICAgIGlmIGRhdGEuZ2V0KCJ2ZXJzaW9uIikgIT0gNDQ6CiAgICAgICAgaXNzdWVzLmFwcGVuZChmIntwYXRofTogV29ya0ludGVudCBjYW5kaWRhdGUgcmVxdWlyZXMgUmVnaXN0cnkgdjQ0IikK']),
    ]),
  ]),
  "harness/governance_engineering_check.py": Object.freeze([
    '89b74399173d2ec8de9bec9637721446b1632ca2ef9986c56f012a1ba0253af7',
    '590a34d9e8421a53edc82df9568ee110e865b259932c8cc04d5f6fb7cec4e13a',
    Object.freeze([
      Object.freeze([8429, 170, '']),
      Object.freeze([9547, 246, 'ICAgIF9sZWdhY3lfZ292ZXJuYW5jZV9yZWFkX2ltcG9ydF9pc3N1ZXMsIF9rZXJuZWxfb3BlcmF0aW9uYWxfcmVmZXJlbmNlX2lzc3VlcywgX2tlcm5lbF9kZWNpc2lvbl9yZWZlcmVuY2VfaXNzdWVzLCBfZGVjaXNpb25fY2Fwc3VsZV9zdHJ1Y3R1cmFsX3JlcGxheV9pc3N1ZXMsIF9hdHNfY2FuZGlkYXRlLmludGVncmF0aW9uX2lzc3VlcywgX3Byb3Bvc2FsX2NhbmRpZGF0ZS5pbnRlZ3JhdGlvbl9pc3N1ZXMsIF9yZXF1ZXN0X3NldF9jYW5kaWRhdGUuaW50ZWdyYXRpb25faXNzdWVzLCBfb3duZXJfZ3JhcGhfY2FuZGlkYXRlLmludGVncmF0aW9uX2lzc3VlcywK']),
      Object.freeze([21950, 440, 'ICAgIGlzc3Vlcy5leHRlbmQoX2FyY2hpdGVjdHVyZV9kZWNpc2lvbl9yZWNvcmRfdjJfaXNzdWVzKAogICAgICAgIGRhdGEsIHBhdGgsIHJlcG9fcm9vdCwgYWdlbnRfcm9vdCwKICAgICkpCiAgICBpc3N1ZXMuZXh0ZW5kKF9jYXBhYmlsaXR5X3JlZ2lzdHJ5X2lzc3VlcygKICAgICAgICBkYXRhLCBwYXRoLCByZXBvX3Jvb3QsIGFnZW50X3Jvb3QsCiAgICApKQogICAgaXNzdWVzLmV4dGVuZChfcGxhbm5pbmdfY2FwYWJpbGl0eV9vd25lcnNoaXBfaXNzdWVzKAogICAgICAgIGRhdGEsIHBhdGgsIHJlcG9fcm9vdCwgYWdlbnRfcm9vdCwKICAgICkpCiAgICBpc3N1ZXMuZXh0ZW5kKF9wcm9qZWN0X3NvdXJjZV9zbmFwc2hvdF9pc3N1ZXMoCiAgICAgICAgZGF0YSwgcGF0aCwgcmVwb19yb290LCBhZ2VudF9yb290LAogICAgKSkKICAgIGlzc3Vlcy5leHRlbmQoX2V2aWRlbmNlX2NsYWltX3BvcnRhYmxlX2lzc3VlcygKICAgICAgICBkYXRhLCBwYXRoLCByZXBvX3Jvb3QsIGFnZW50X3Jvb3QsCiAgICApKQo=']),
      Object.freeze([22971, 455, '']),
      Object.freeze([23444, 2, '']),
      Object.freeze([24093, 105, 'ICAgICAgICAgICAgaXNzdWVzLmFwcGVuZChmIntwYXRofToge2ZpZWxkfSBtdXN0IHJlbWFpbiB0aGUgY2Fub25pY2FsIHY0NCB2YWx1ZSIpCg==']),
    ]),
  ]),
  "harness/test_governance_engineering_integration.py": Object.freeze([
    'fe0fe04cda3e43610a3020f76017c88b217daf3e394e6d9511010749590ea4e3',
    '5544a5b8abb08e9d20158010796291b2a002f2b4a269f737232bf72d26837705',
    Object.freeze([
      Object.freeze([229, 76, '']),
      Object.freeze([12981, 67, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKGRhdGFbInZlcnNpb24iXSwgNDQpCg==']),
      Object.freeze([15673, 67, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKGRhdGFbInZlcnNpb24iXSwgNDQpCg==']),
      Object.freeze([16072, 67, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKGRhdGFbInZlcnNpb24iXSwgNDQpCg==']),
      Object.freeze([16473, 67, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKGRhdGFbInZlcnNpb24iXSwgNDQpCg==']),
      Object.freeze([30780, 103, 'ICAgICAgICBzZWxmLmFzc2VydFRydWUoYW55KCJyZXF1aXJlcyB0aGUgZXhhY3Qgc2hhZG93IGJpbmRpbmciIGluIGlzc3VlCiAgICAgICAgICAgICAgICAgICAgICAgICAgICBmb3IgaXNzdWUgaW4gaXNzdWVzKSwgaXNzdWVzKQo=']),
    ]),
  ]),
  "harness/test_governance_evolve_locator_integration.py": Object.freeze([
    '582f8ef3c9161e72bc0ab30aa5b71870b179ce9d267d10e0f7519f41849d14e4',
    '80e5cfe764d13b7b9e0d1562f7d43dbf64766204b71e4219ecb04e013dce9f10',
    Object.freeze([
      Object.freeze([260, 76, '']),
      Object.freeze([1000, 67, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKGRhdGFbInZlcnNpb24iXSwgNDQpCg==']),
    ]),
  ]),
  "harness/test_governance_local_command_observation_producer_integration.py": Object.freeze([
    'ad187b0e73936fceddf00ab64150319e70e55689186eb66db5c199bc97da8660',
    '00486ddf0299870a8cf9b4b9459fd57799aaeec1945c5297e79274924094b9f8',
    Object.freeze([
      Object.freeze([270, 76, '']),
      Object.freeze([1023, 67, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKGRhdGFbInZlcnNpb24iXSwgNDQpCg==']),
    ]),
  ]),
  "harness/test_local_go_package_impact_prescan_registry.py": Object.freeze([
    '5829344be884c68a0f9a83e9e6ce0d78af33c5f62db748f8565c71550548db5c',
    'ab9a0b29d3970d180835b007428de3de790860e7d385ef8228cf249613e9743e',
    Object.freeze([
      Object.freeze([205, 76, '']),
      Object.freeze([1101, 67, 'ICAgICAgICBzZWxmLmFzc2VydEVxdWFsKGRhdGFbInZlcnNpb24iXSwgNDQpCg==']),
    ]),
  ]),
});

export const REGISTRY_V45_ADDED_SHA256 = Object.freeze({
  "docs/adr/ADR-0150-declared-decision-transaction-consistency-preflight-v1.md": '748c137a7c26d3ac53af60fb6e72c44c9938869b070b853fc0709eaa4f9b204e',
  "docs/adr/ADR-0154-transaction-preflight-source-governance-registry-v45.md": '2ea5542f0c02087d2e64d9484878224373a0454db5212f20918ea1616da29720',
  "harness/governance_engineering/registry_version.py": 'bc3376c1db039f156f8f61abd4801febea360910898705fd3d21508baff7db27',
  "harness/governance_engineering/transaction_preflight_candidate.py": '4d01f3fa07a7d391d49653b51fb86249a73c0fc416807d43147473dec9bcba08',
  "harness/governance_engineering/transaction_preflight_governance.py": '470c9d184ee786dce43fcd55b5004e5cb9f88f36966b0a9437ac45a98ad09a7c',
});
