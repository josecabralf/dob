# dob

`dob` folds a project's PostgreSQL migration files into one [mermaid](https://mermaid.js.org) entity-relationship diagram with annotations.

A migration directory records how a schema changed. To learn what the schema is now, a coding agent has to read every file and apply the changes in its head. `dob` does that work once, so the agent reads one file that shows the current tables, columns, keys, and types.

A diagram that is wrong without saying so is worse than no diagram. `dob` lists every statement that it does not understand, with the file and line to read.

`dob` never connects to a database and never runs a migration.

## Install

You need Go 1.27.5 or later.

```sh
go install github.com/josecabralf/dob/cmd/dob@latest
```

## Usage

Create a file `dob.yaml` in your project. List the migration directories in the order in which your application applies them:

```yaml
migrations:
  - db/core
  - db/*
out: docs/schema.md
```

Run `dob` in the directory of that file. It writes the diagram to `docs/schema.md`. Commit this file.

Coding agents do not find the file by themselves, so name it in the instructions that they read, such as `AGENTS.md` or `CLAUDE.md`:

```markdown
`docs/schema.md` is the current database schema. Read it instead of the migrations.
After you add or change a migration, run `dob`.
```

The same migrations always give the same bytes. To check in CI that the committed file is current, install `dob` there and run this command:

```sh
dob && git diff --exit-code docs/schema.md
```

It fails if somebody changed the schema and did not run `dob`. Use the same version of `dob` in CI and on your machine, because another version can write the file differently.

These are all the ways to call `dob`:

| Call | Effect |
| --- | --- |
| `dob` | Reads `dob.yaml` in the current directory. |
| `dob -c path/to/dob.yaml` | Reads another config file. |
| `dob db/core db/billing` | Reads no config file. Applies these directories in this order and prints to stdout. |

In each directory, `dob` reads the `*.sql` files in the order of their leading version numbers. It does not read subdirectories. It skips the rollback part of a migration for goose, sql-migrate, dbmate, tern, and golang-migrate, and it finds out by itself which format a file has.

The exit code is 0 if `dob` wrote the diagram. It is 1 if there was an error, and the file from the previous run then stays as it was.

## Configuration

Paths in `dob.yaml` are relative to the file itself, and so are the paths in the output and in messages. The result does not depend on the directory in which you run `dob`.

One config file describes one database. If your project has several databases, write one config file for each of them.

| Key | Value |
| --- | --- |
| `migrations` | Required. A list of directories. |
| `out` | The file to write. Its directory must exist. Without this key, `dob` prints to stdout. |
| `types` | Descriptions of types that the migrations use but do not define. |
| `relations` | References between columns that the database does not enforce. |

### `migrations`

`dob` applies all files of the first directory, then all files of the second one, and so on.

- An entry can be a glob, such as `db/*` or `services/*/migrations`. It expands in alphabetical order. One `*` stands for one directory level, and `**` does not work.
- `dob` applies a directory once, at its first position. With `db/core` before `db/*`, the core schema comes first, and a new directory in `db` needs no change in the config.
- A glob skips files and directories without migrations.
- Put an entry that starts with `*` in quotes, because YAML gives that character another meaning.

### `types`

`dob` finds enums, domains, and composite types in the migrations. For other types, such as those from an extension, you can write a description:

```yaml
types:
  citext: case-insensitive text, from the citext extension
  gis.geometry: a shape, from PostGIS
```

The list of types in the output then has your text instead of `not defined in these migrations`. A name without a schema means the schema `public`.

### `relations`

Some references have no foreign key, for example between the schemas of two services. List them so that the diagram shows them:

```yaml
relations:
  support.tickets.user_id: core.users.id
```

The first column refers to the second one. Write each column as `schema.table.column`, or as `table.column` for a table in `public`. Use the current names, not those from an old migration. The diagram shows the reference as a dashed line with the label `not enforced`.

In `types` and `relations`, a name that needs double quotes in SQL also needs them here. Put single quotes around the whole name for YAML, such as `'orders."User"'`.

## Example

The directory `db` has two files. The first one is `1_init.sql`:

```sql
CREATE TYPE user_status AS ENUM ('active', 'blocked');

CREATE TABLE users (
    id UUID PRIMARY KEY,
    email CITEXT NOT NULL UNIQUE,
    status user_status NOT NULL DEFAULT 'active',
    name VARCHAR(255) -- Free-form, shown on invoices.
);

-- One invoice per user and month.
CREATE TABLE invoices (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users ON DELETE CASCADE,
    month DATE NOT NULL,
    amount NUMERIC(10, 2) NOT NULL CHECK (amount >= 0),
    UNIQUE (user_id, month)
);
```

The second one is `2_payments.sql`:

```sql
ALTER TABLE users RENAME COLUMN name TO display_name;

ALTER TABLE invoices RENAME COLUMN amount TO amount_cents;
ALTER TABLE invoices ALTER COLUMN amount_cents TYPE BIGINT USING amount_cents * 100;
-- Set when the payment provider confirms.
ALTER TABLE invoices ADD COLUMN paid_at TIMESTAMP WITH TIME ZONE;
CREATE INDEX ON invoices (user_id) WHERE paid_at IS NULL;

CREATE VIEW unpaid AS SELECT id FROM invoices WHERE paid_at IS NULL;
```

`dob db` prints this:

````markdown
```mermaid
erDiagram
%% Generated by dob from 2 migrations. Do not edit.
%%   db (2, through 2_payments.sql)
%% Columns are NOT NULL unless marked "null". In column types "_" replaces characters mermaid rejects: core_id is core.id.
%% Not modelled, read the source:
%%   db/2_payments.sql:9: view unpaid
%% Types:
%%   enum user_status: active | blocked
%%   type citext: not defined in these migrations

%% invoices: One invoice per user and month.
%%   paid_at: Set when the payment provider confirms.
%%   check (amount_cents >= 0)
%%   unique (user_id, month)
%%   index (user_id) where paid_at IS NULL
"invoices" {
  bigint id PK "identity always"
  uuid user_id FK
  date month
  bigint amount_cents
  timestamptz paid_at "null"
}
"users" ||--o{ "invoices" : "user_id -> id, on delete cascade"

%%   display_name: Free-form, shown on invoices.
"users" {
  uuid id PK
  citext email UK
  user_status status "default 'active'"
  varchar(255) display_name "null"
}
```
````

## Errors and warnings

An error stops `dob`, and the exit code is 1. An error in a migration names the file and line:

```
dob: db/billing/00001_init.sql:5: billing.invoices references core.users, which no earlier migration creates
```

| Message | What to do |
| --- | --- |
| `open dob.yaml: no such file or directory` | Change to the directory of the config file, or pass its path with `-c`. |
| `use either -c or directories, not both` | Remove the directories, or remove `-c`. |
| `yaml: line ...` | Correct the YAML syntax near that line. |
| `more than one YAML document` | Remove the `---` line, or move the second part to a config file of its own. |
| `dob has no key ...` | Correct the name of the key in the config file. |
| `cannot unmarshal ...` | Correct the value on that line. For example, `migrations` must be a list. |
| `migrations has no entries`, `migrations has an empty entry` | Write at least one directory under `migrations`, and none that is empty. |
| `... matches no directory with migration files` | Correct the entry or remove it. Each entry must match at least one directory with migrations. |
| `... has no migration files` | Correct the directory in the arguments of `dob`. |
| `open ...: no such file or directory` for the file in `out` | Create the directory of that file. |
| `types: ... is not the name of a type`, `types: ... has no description` | Write the name without modifiers, such as `geometry` for `geometry(Point)`, and give it a description. |
| `relations: ... is not a column ...` | Write both sides as `schema.table.column` or `table.column`. |
| `types: ... is listed twice`, `relations: ... is listed twice` | Remove one of the two entries. They are two spellings of the same name. |
| `... this string never closes`, and the same for a comment or a quoted name | Check that the file is SQL for PostgreSQL. |
| Any other message with a migration file and line, such as `... does not exist` | The statement does not fit the schema that the earlier files produce. Check the order of the directories in `migrations`, and that no directory is missing. |
| `a change of search_path is not supported ...` | `dob` cannot read this migration. If your migration tool lets you change it, remove the statement and write the schema in front of each name. |

`dob` prints a warning to stderr and still writes the diagram. The exit code is 0.

| Warning | What to do |
| --- | --- |
| `types: ignored ..., because a migration defines it` | Remove the type from `types`. The output has the definition from the migration. |
| `relations: skipped ...: ... does not exist` | Correct the entry in `relations`. A migration may have renamed or dropped the column or its table. |
| `relations: skipped ...: ... is not in the diagram, see "Not modelled"` | Remove the entry. `dob` lists the table or view, but does not know this column. |
| `relations: skipped ...: ... is a partition of ...` | Use the column of the partitioned table that the warning names. |
| `relations: skipped ...: a foreign key enforces it` | Remove the entry. The diagram shows the foreign key. |
| `the diagram has ... characters ...` | Nothing if only agents read the file, because its text is complete. To draw the diagram, raise `maxTextSize` in the configuration of your mermaid viewer, or use one config file for each group of directories that do not refer to each other. |

## How to read the output

Everything about one table is on consecutive lines, so you can search for a table by name and read only that part.

- The lines that start with `%%` above a table hold the comments on the table and its columns, its checks, unique constraints of several columns, indexes, and partitions. In these lines, the text after `--` is a comment.
- Each column line has the type, the name, and the marks `PK`, `FK`, and `UK`. `UK` means that the column is unique by itself.
- The quoted text on a column line holds `null`, the default, the identity, or the generated expression. A column without `null` is `NOT NULL`.
- The lines below a table are its own foreign keys. The label reads `column -> referenced column`. A dashed line, such as `||..o{`, with the label `not enforced` is a reference from `relations`.

The ends of the line come from the constraints on the columns that refer:

| Mark | Meaning |
| --- | --- |
| `\|\|` | Every row refers to a row, because the referring columns are `NOT NULL`. |
| `\|o` | The reference is optional. |
| `o{` | Several rows can refer to the same row. |
| `o\|` | At most one row can refer to the same row, because the referring columns are unique. |

Mermaid rejects some characters in names. `dob` replaces them with `_`, and writes `_` before a name such as `pk` or `2fa`. The quoted text then has the real name, such as `named 'Odd Name'`. In quoted text on a column line, `dob` writes `~` as `#126;`, which mermaid draws as `~`.

### Where comments come from

`dob` keeps the `--` and `/* */` comments of the migrations, and `COMMENT ON` for tables, columns, and types:

- A comment directly above a column, a constraint, or a `CREATE` statement belongs to it. So does a comment at the end of its line. A blank line between them breaks this link.
- A comment above an `ALTER TABLE` that only adds one column or constraint belongs to what it adds. `dob` leaves out the comments above other `ALTER` statements.
- `COMMENT ON` replaces the comment from the source.

A heading above a group of columns becomes the comment of the first column, unless a blank line follows the heading.

### What "Not modelled" means

`dob` applies `CREATE` statements for tables, partitions, indexes, enums, domains, and composite types. It applies `ALTER` and `DROP` for the same objects and for schemas. It ignores statements that cannot change a table, such as `INSERT`, `GRANT`, and `ALTER ... OWNER TO`. It lists everything else under "Not modelled" with the file and line:

- **Statements.** Examples are views, functions, triggers, and `DO` blocks. The diagram does not include their effect, so read them in the source. When a migration drops a view, function, or trigger, its entry goes away.
- **Clauses and actions.** Examples are `DEFERRABLE`, `NOT VALID`, `COLLATE`, and `ENABLE ROW LEVEL SECURITY`. The rest of the statement is in the diagram. When a migration runs `VALIDATE CONSTRAINT`, the entry for `NOT VALID` goes away.
- **Renames.** `dob` puts the current names of columns in expressions. If an expression can have the old name of a type, a schema, or an enum value, `dob` lists the statement that changed the name.
- **`CASCADE`.** `dob` drops the foreign keys, columns, defaults, and domains that Postgres drops. If a listed object or an expression can depend on what is dropped, `dob` lists the `DROP` statement too.
- **Tables known in part.** `CREATE TABLE ... AS`, `LIKE`, and `INHERITS` can add columns that `dob` does not know. A detached partition can have keys, checks, and indexes that `dob` does not know. Such a table is marked `incomplete`. `dob` lists every later statement on a column that it does not know.
- **Go migrations.** They have no line number.

A type that neither a migration nor `types` explains appears as `not defined in these migrations`.

Names without a schema belong to `public`, and the output omits `public.`.

## License

[MIT](LICENSE)
