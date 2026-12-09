const EMPLOYEE_RUNTIME_SQL: &str = "
CREATE TABLE employee_account (
  employee_id INTEGER PRIMARY KEY,
  display_name TEXT NOT NULL,
  work_email TEXT NOT NULL,
  deleted_at INTEGER
);
CREATE TABLE employee_visibility_audit (
  employee_id INTEGER PRIMARY KEY REFERENCES employee_account (employee_id),
  action TEXT NOT NULL
);
PRAGMA user_version = 1;
-- fixture-read-query
SELECT employee_id FROM employee_account WHERE deleted_at IS NULL;
";
