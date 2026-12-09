use super::*;

const FIXTURE: &str = include_str!(
    "../../../../../../docs/contracts/fixtures/authorized-transaction-spec-unsigned-projection-v1.json"
);

fn fixture_bytes() -> &'static [u8] {
    FIXTURE
        .strip_suffix('\n')
        .expect("golden has one terminal LF")
        .as_bytes()
}

fn fixture() -> AuthorizedTransactionSpecProjectionClosure {
    serde_json::from_slice(fixture_bytes()).expect("parse ATS projection fixture")
}

mod boundary;
mod contract;
mod relations;
mod strict;
