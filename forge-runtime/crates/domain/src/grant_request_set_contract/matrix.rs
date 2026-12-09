use std::collections::{BTreeMap, HashMap, HashSet};

use super::{
    GrantRequestRelation, GrantRequestSetContractError, GrantRequestSetEntry, RequestRole, invalid,
    wire,
};

pub(super) fn validate_matrix(
    entries: &[GrantRequestSetEntry],
    rows: &[GrantRequestRelation],
) -> Result<(), GrantRequestSetContractError> {
    validate_row_order(rows)?;
    let by_request = entries
        .iter()
        .map(|entry| {
            (
                entry.proposal_bound_grant_request.request_sha256.as_str(),
                entry,
            )
        })
        .collect::<HashMap<_, _>>();
    validate_row_coverage(rows, &by_request)?;
    let mut groups: BTreeMap<&str, Vec<&GrantRequestRelation>> = BTreeMap::new();
    for row in rows {
        groups
            .entry(row.primary_request_sha256.as_str())
            .or_default()
            .push(row);
    }
    for (primary, group) in groups {
        let entry = by_request
            .get(primary)
            .ok_or_else(|| invalid("relation matrix references an absent primary request"))?;
        validate_group(primary, entry, &group, &by_request)?;
    }
    Ok(())
}

fn validate_row_order(rows: &[GrantRequestRelation]) -> Result<(), GrantRequestSetContractError> {
    let keys = rows
        .iter()
        .map(|row| {
            (
                row.primary_request_sha256.as_str(),
                row.request_role.as_str(),
                row.request_sha256.as_str(),
            )
        })
        .collect::<Vec<_>>();
    if keys.windows(2).all(|pair| pair[0] < pair[1]) {
        Ok(())
    } else {
        Err(invalid(
            "grant_relation_matrix must be strictly tuple-sorted and unique",
        ))
    }
}

fn validate_row_coverage(
    rows: &[GrantRequestRelation],
    entries: &HashMap<&str, &GrantRequestSetEntry>,
) -> Result<(), GrantRequestSetContractError> {
    let requests = rows
        .iter()
        .map(|row| row.request_sha256.as_str())
        .collect::<HashSet<_>>();
    if rows.len() == entries.len()
        && requests.len() == entries.len()
        && entries.keys().all(|request| requests.contains(request))
    {
        Ok(())
    } else {
        Err(invalid("each entry must have exactly one relation row"))
    }
}

fn validate_group(
    primary_sha: &str,
    primary: &GrantRequestSetEntry,
    rows: &[&GrantRequestRelation],
    entries: &HashMap<&str, &GrantRequestSetEntry>,
) -> Result<(), GrantRequestSetContractError> {
    let role = |kind| {
        rows.iter()
            .filter(|row| row.request_role == kind)
            .copied()
            .collect::<Vec<_>>()
    };
    let primary_rows = role(RequestRole::Primary);
    let verifier_rows = role(RequestRole::Verifier);
    let compensation_rows = role(RequestRole::Compensation);
    if primary_rows.len() != 1 || primary_rows[0].request_sha256 != primary_sha {
        return Err(invalid(
            "each primary relation must self-reference exactly once",
        ));
    }
    if verifier_rows.len() != 1 || compensation_rows.len() > 1 {
        return Err(invalid(
            "each primary needs one verifier and at most one compensation",
        ));
    }
    let verifier = support(entries, verifier_rows[0])?;
    validate_verifier(primary, verifier)?;
    validate_compensation(primary, &compensation_rows, entries)?;
    validate_support_terminal(verifier)?;
    for row in compensation_rows {
        validate_support_terminal(support(entries, row)?)?;
    }
    Ok(())
}

fn support<'a>(
    entries: &HashMap<&str, &'a GrantRequestSetEntry>,
    row: &GrantRequestRelation,
) -> Result<&'a GrantRequestSetEntry, GrantRequestSetContractError> {
    entries
        .get(row.request_sha256.as_str())
        .copied()
        .ok_or_else(|| invalid("relation matrix references an absent support request"))
}

fn validate_verifier(
    primary: &GrantRequestSetEntry,
    support: &GrantRequestSetEntry,
) -> Result<(), GrantRequestSetContractError> {
    let declaration = &primary.transaction.verifier;
    let selected = selected(support)?;
    let request = &support.proposal_bound_grant_request;
    if selected.capability != declaration.capability
        || !same_json(&request.subject, &declaration.principal)?
    {
        return Err(invalid(
            "verifier request differs from the primary declaration",
        ));
    }
    let timeout = declaration.timeout_ms;
    if support.requested_action.usage.timeout_ms > timeout
        || support.transaction.budget.timeout_ms > timeout
        || request.budget.timeout_ms > timeout
    {
        return Err(invalid(
            "verifier request, transaction, or action timeout exceeds declaration",
        ));
    }
    Ok(())
}

fn validate_compensation(
    primary: &GrantRequestSetEntry,
    rows: &[&GrantRequestRelation],
    entries: &HashMap<&str, &GrantRequestSetEntry>,
) -> Result<(), GrantRequestSetContractError> {
    let declaration = &primary.transaction.compensation;
    let required = declaration.applicability == "required";
    if required != (rows.len() == 1) {
        return Err(invalid(
            "compensation relation must exactly follow primary applicability",
        ));
    }
    if let Some(row) = rows.first() {
        let entry = support(entries, row)?;
        let selected = selected(entry)?;
        if Some(&selected.capability) != declaration.capability.as_ref()
            || Some(&entry.proposal_bound_grant_request.requested_action_sha256)
                != declaration.requested_action_sha256.as_ref()
        {
            return Err(invalid(
                "compensation request differs from the primary declaration",
            ));
        }
    }
    Ok(())
}

fn validate_support_terminal(
    entry: &GrantRequestSetEntry,
) -> Result<(), GrantRequestSetContractError> {
    if entry.transaction.compensation.applicability == "not_applicable" {
        Ok(())
    } else {
        Err(invalid(
            "support requests cannot recursively require compensation",
        ))
    }
}

fn selected(
    entry: &GrantRequestSetEntry,
) -> Result<&crate::kernel_decision_contract::DecisionOption, GrantRequestSetContractError> {
    entry
        .transaction
        .options
        .iter()
        .find(|option| option.option_id == entry.transaction.selected_option_id)
        .ok_or_else(|| invalid("selected_option_id does not resolve"))
}

fn same_json<L: serde::Serialize, R: serde::Serialize>(
    left: &L,
    right: &R,
) -> Result<bool, GrantRequestSetContractError> {
    Ok(wire::canonical_with_max(left, 1_048_576)? == wire::canonical_with_max(right, 1_048_576)?)
}
