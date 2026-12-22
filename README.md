# dob

`dob` folds a project's PostgreSQL migration files into one [mermaid](https://mermaid.js.org) entity-relationship diagram with annotations.

A migration directory records how a schema changed. To learn what the schema is now, a coding agent has to read every file and apply the changes in its head. `dob` does that work once, so the agent reads one file that shows the current tables, columns, keys, and types.

A diagram that is wrong without saying so is worse than no diagram. `dob` lists every statement that it does not understand, with the file and line to read.

`dob` never connects to a database and never runs a migration.
