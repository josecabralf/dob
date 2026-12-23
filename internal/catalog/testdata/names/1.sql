CREATE SCHEMA other;

-- A generated name must be free in the whole schema.
CREATE TABLE taken (id int CONSTRAINT clash_a_fkey PRIMARY KEY, x int CONSTRAINT clash_b_check CHECK (x > 0));
CREATE TABLE clash_pkey (id int);
CREATE TABLE clash_a_key (id int);
CREATE INDEX clash_c_idx ON taken (x);
CREATE DOMAIN clash_d AS int CHECK (VALUE > 0);
CREATE TYPE clash_d_key AS (x int);
CREATE VIEW clash_e_key AS SELECT 1 AS one;
CREATE TABLE clash (
    id int PRIMARY KEY,
    a int UNIQUE REFERENCES taken,
    b int CHECK (b > 0) CHECK (b < 9) UNIQUE,
    c int,
    d int CHECK (d > 0) UNIQUE,
    e int UNIQUE,
    FOREIGN KEY (a) REFERENCES taken,
    CONSTRAINT clash_c_key CHECK (c > 0),
    UNIQUE (c),
    CHECK (b < c),
    CHECK (true)
);
CREATE INDEX ON clash (c);
CREATE INDEX ON clash (c);

CREATE TABLE other.clash (id int PRIMARY KEY, a int UNIQUE REFERENCES public.taken, b int CHECK (b > 0));
CREATE INDEX ON other.clash (a);

CREATE TABLE a_table_with_quite_a_long_name_for_testing (
    another_rather_long_column_name_here int REFERENCES taken UNIQUE CHECK (another_rather_long_column_name_here > 0),
    this_column_name_is_longer_than_the_sixty_three_bytes_that_postgres_keeps int UNIQUE
);
CREATE TABLE ñandúes_con_un_nombre_larguísimo_para_probar_el_corte (
    ñandúes_con_un_nombre_larguísimo_para_probar_el_corte int UNIQUE
);

CREATE TABLE expr (a int, b text, c jsonb, at timestamptz, "Odd" text, "case" text);
CREATE INDEX ON expr ((a + 1), (a + 2), lower(b), b);
CREATE INDEX ON expr (((c ->> 'x')::int), ((c ->> 'y')::text), (b::varchar(3)), a);
CREATE INDEX ON expr (((at AT TIME ZONE 'utc')::date));
CREATE INDEX ON expr (coalesce(b, 'x'), (c -> 'x'), CAST(c ->> 'z' AS bigint));
CREATE INDEX ON expr (pg_catalog.upper("Odd"), "case" DESC, trim(b)) INCLUDE (a);

-- Which columns a check names decides its own name.
CREATE TABLE checks (
    date date CHECK (date > date '2020-01-01'),
    "user" text CHECK ("user" <> user),
    time time CHECK (time > '10:00'::time without time zone),
    at timestamptz CHECK (checks.at AT TIME ZONE 'utc' > '2020-01-01'::timestamp without time zone),
    year int CHECK (year > extract(year FROM at)),
    lower text CHECK (lower(b) = b),
    b text,
    v text CHECK (v COLLATE "C" ~ '^b$' AND v = CAST(v AS text))
);

CREATE SCHEMA o;
CREATE TABLE o.two_checks (a int, b int);
ALTER TABLE o.two_checks ADD CHECK (a > b), ADD c int CHECK (c > a);
CREATE TABLE o.own_index (a int NOT NULL, b int NOT NULL);
CREATE UNIQUE INDEX own_index_pkey ON o.own_index (b);
ALTER TABLE o.own_index ADD PRIMARY KEY (a), ADD CONSTRAINT x UNIQUE USING INDEX own_index_pkey;
CREATE TABLE o.whole_row (a int, whole_row int);
ALTER TABLE o.whole_row DROP COLUMN whole_row, ADD b int CHECK (num_nonnulls(whole_row, a) > 0);
CREATE TYPE o.mood AS ENUM ('x');
CREATE INDEX feeling ON o.whole_row (a);
ALTER TYPE o.mood RENAME TO feeling;
CREATE TABLE o.parted (a int PRIMARY KEY) PARTITION BY RANGE (a);
CREATE TABLE o.part PARTITION OF o.parted DEFAULT;
CREATE TABLE o.refers (a int REFERENCES o.parted);
ALTER TABLE o.refers ADD FOREIGN KEY (a) REFERENCES o.parted;
