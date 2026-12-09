# Source-bound deletion assessment v1 — staged design

Wave 2 §11 A asks Impact to bring together the employee data, the DELETE
path, query/migration evidence, strategy tradeoffs, and review needs. Go
`deletionimpact.BuildAssessment` reconstructs three native views for the
same caller-selected source capture and keeps their original reports:

- `delete_data_impact` contains the [authored DELETE path](source-bound-delete-data-impact-v1-stage.md)
  only when the explicit association, native Go call, and table witnesses
  match. Its test references are lexical, not execution results.
- `data_lifecycle` contains the [selected asset and migration evidence](source-bound-data-lifecycle-preview-v1-stage.md),
  including declared or unknown classifications, requirements and tradeoffs
  for hard delete, soft delete, and anonymize/retention. Data, Security, QA
  and Release are advisory lanes pending evidence. No strategy is selected.
- `query_filter` contains the [lexical query observation](source-bound-sqlite-query-filter-v1-stage.md)
  for the same lifecycle table, including an `unknown` native result when no
  supported statement is observed. The field is null if the lifecycle table
  itself is not observed. Filters do not require a selected HTTP association
  and do not imply that the DELETE path calls any such query.

The [outer contract](contracts/source-bound-delete-assessment-v1.schema.json)
seals the intact reports. Its replay takes the original source request, not
caller-supplied report data. It projects only observations and advisory
tradeoffs; runtime API/UI behavior, permissions and RBAC, audit, retentions,
restore, test execution, and default filters are not established here. No
evidence in this assessment approves deletion or completes the employee
scenario.
