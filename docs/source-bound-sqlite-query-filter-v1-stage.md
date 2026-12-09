# Source-bound SQLite query-filter observation v1 — staged design

The source side of Wave 2 §11 A includes a concrete SQL statement in the
synthetic employee fixture:

```sql
SELECT employee_id FROM employee_account WHERE deleted_at IS NULL;
```

`sqlitemigrationlexical.BuildQueryFilter` selects one exact captured Rust
migration file, its existing lexical constant, and a normalized table name.
It binds exact capture membership before any SQL observation. The closed
grammar admits only a complete, terminated `SELECT <column> FROM <table>
WHERE <column> IS NULL` frame. The selected table and both columns must have
lexical declarations in the same selected Rust literal. The report contains
half-open source byte ranges for each query and its table, projected column,
predicate, table declaration, and column declarations.

It does not include quoted names, aliases, wildcard projections, compound
predicates, or qualified tables. The unquoted expression keywords `cast`,
`current_date`, `current_time`, `current_timestamp`, and `raise` are not
column witnesses.
A comment, string, other Rust constant, or unrelated table cannot supply a
match. Ambiguous SQL framing, such as the
native lexer's unsupported compound trigger form, rejects the observation.
A missing selected table or no matching frame yields `unknown`, not an
absence or safety finding. Multiple exact matches retain source order.

The [separate output contract](contracts/source-bound-sqlite-query-filter-v1.schema.json)
does not change the original migration declaration or DELETE/data reports.
`ReplayQueryFilter` rebuilds it from the original exact capture and preimage;
schema shape alone does not verify ranges or provenance. The observation
does not run SQLite, assert a valid or deployed schema, select soft delete,
prove that the runtime API uses the statement, or show that all read paths
filter deleted records. Employee deletion and its review lanes remain open.
