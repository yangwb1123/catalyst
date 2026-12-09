use super::*;

const FIXTURE: &[u8] = include_bytes!(
    "../../../../../../docs/contracts/fixtures/proposal-bound-grant-request-v1.json"
);

fn fixture_bytes() -> &'static [u8] {
    FIXTURE
}

fn fixture() -> ProposalBoundGrantRequestClosure {
    serde_json::from_slice(fixture_bytes()).expect("parse proposal-bound Grant request fixture")
}

mod contract;
mod relations;
mod strict;
