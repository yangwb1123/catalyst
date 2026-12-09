// Package changeplanning derives provisional advisory planning material for a
// single declared change. Build is pure: it reads supplied bytes, not paths,
// runs no tools and has no workflow, approval, or execution authority.
//
// Every selected source is an included regular ADR-0070 entry verified by
// path and exact content. Distinct context and design paths bind provenance;
// they do not prove that the documents are complete, current, or authoritative.
// Numeric inputs are caller declarations, with separate cost and hazard bases;
// exact source witnesses are not semantic approval of those declarations.
//
// Cost uses seven independent rows in person-minutes over a declared horizon.
// Each estimate has a range and basis; candidate bands use the upper endpoint.
// A missing estimate makes the total unknown even when other rows have a
// known subtotal. Explicit zero differs from a declared not-applicable row.
//
// Risk uses separate declared 1–4 likelihood and impact ordinals, not a
// probability scale or adopted numeric policy. The strongest known severity
// is retained even when aggregate severity is unknown. A mitigation remains
// a proposal and cannot reduce residual risk or accept it.
//
// Routing uses the exact pinned profile and backend trigger policy bytes,
// taking the maximum of explicit floors; it does not discover triggers or
// establish effective materiality. A known L3/L4 floor or high/critical hazard
// requires independent risk review; no known trigger leaves it undetermined.
//
// Optional impact is a same-capture Go HTTP lexical pre-scan only. Its summary
// hashes the complete canonical pre-scan wire, not that wire's embedded seal.
// Neither matched paths nor a stale or missing index settle compatibility,
// migration, operation, reversibility, security/privacy, or testing. This
// report is not the Assessment Join or a final artifact; G3 always remains
// ineligible. Replay independently reconstructs the exact compact report.
package changeplanning
