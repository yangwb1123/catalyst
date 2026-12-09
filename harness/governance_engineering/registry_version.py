"""Exact active Registry identity; historical scaffold inverses own their pins."""

ACTIVE_REGISTRY_VERSION = 45
ACTIVE_POLICY_SHA256 = "4fe471b6c8929277a69573913ab63902063801fff2d23dc9abcc3b1467804b3d"
PREDECESSOR_POLICY_SHA256 = "ffcf56677ab8be718df2e5c4f5e15e27abfc281d8aaea8e4ce09ef63ebb3d02c"
PREDECESSOR_SCOPE_SHA256 = "8ba82b638e8031f0d1be2b9ea6d522a4b9cf064a4ed532e1f0d3281f2dfe874c"

PREFLIGHT_POLICY_KEY = "transaction_consistency_preflight_v1_candidate_contract"
PREFLIGHT_RUNTIME_BINDING_SUFFIX = (
    "_and_proposed_transaction_consistency_preflight_v1_catalyst_source_governance_only"
)
