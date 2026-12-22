CREATE TABLE "Odd Name" ("order" int, "a""b" text, "check" int CHECK ("check" > 0), type text, date date, "values" int[][3], PRIMARY KEY ("order"));
/* block /* nested */ ; still comment */
CREATE FUNCTION f(a int) RETURNS int LANGUAGE plpgsql AS $body$ BEGIN RETURN a; END; $body$;
CREATE FUNCTION g() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN CREATE TABLE nope(x int); RETURN NEW; END $$;
CREATE TABLE d1 (
  a int DEFAULT 1 + 2 * 3 NOT NULL,
  b text NOT NULL DEFAULT 'it''s; -- not a comment',
  c text DEFAULT E'a\'b;c' COLLATE "C" UNIQUE,
  d timestamp(3) with time zone DEFAULT (now() AT TIME ZONE 'utc') NOT NULL,
  e interval day to second (3) DEFAULT '1 day'::interval,
  f boolean DEFAULT (NULL IS NOT NULL) NOT NULL,
  g double precision, h character varying(20)[], i char, j bit varying(5), k national character varying(7),
  l int GENERATED ALWAYS AS (a * 2) STORED, m numeric(10,2) CONSTRAINT m_pos CHECK (m > 0 AND (m < 5 OR m IS NULL)),
  n text ARRAY, o int CONSTRAINT o_nn NOT NULL CONSTRAINT o_u UNIQUE DEFERRABLE INITIALLY DEFERRED,
  p int REFERENCES "Odd Name" ("order") MATCH FULL ON UPDATE CASCADE ON DELETE SET NULL DEFERRABLE NOT NULL,
  q text DEFAULT CASE WHEN true THEN NULL ELSE 'z' END,
  r jsonb DEFAULT '{}'::jsonb NOT NULL, s time without time zone, t varchar DEFAULT 'x'::character varying NOT NULL,
  u text DEFAULT current_user, v int DEFAULT -1, w text DEFAULT concat('a', ',', 'b') NOT NULL, date date CHECK (date > '2020-01-01'::date)
) WITH (fillfactor=70);
CREATE UNIQUE INDEX i1 ON d1 USING btree (lower(b) text_pattern_ops DESC NULLS LAST, (a + v), c COLLATE "C") INCLUDE (g) WHERE b <> ';';
CREATE INDEX ON d1 USING gin (r jsonb_path_ops);
CREATE TABLE ex (r tsrange, EXCLUDE USING gist (r WITH &&), id int, UNIQUE NULLS NOT DISTINCT (id));
CREATE TABLE evt (id int, at date NOT NULL) PARTITION BY RANGE (at);
CREATE TABLE evt_1 PARTITION OF evt FOR VALUES FROM ('2020-01-01') TO (MAXVALUE);
CREATE TYPE pt AS (x int, y numeric(4,1)); CREATE DOMAIN dd AS text NOT NULL DEFAULT 'a' CONSTRAINT z CHECK (VALUE ~ '^[();]+$');
DO $x$ BEGIN PERFORM 1; END $x$;
CREATE TABLE big1 (id int8 PRIMARY KEY); CREATE TABLE self (id int PRIMARY KEY, parent int REFERENCES self, FOREIGN KEY (id) REFERENCES big1);
