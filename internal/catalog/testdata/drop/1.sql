CREATE SCHEMA s;
CREATE TYPE s.mood AS ENUM ('ok');
CREATE DOMAIN s.moods AS s.mood[];
CREATE TYPE pair AS (x int, y s.moods);

-- Foreign keys and columns of other tables depend on what is dropped.
CREATE TABLE a (id int PRIMARY KEY, code int, m s.mood, CHECK (m IS NOT NULL AND code > 0));
CREATE TABLE b (id int PRIMARY KEY, a_id int REFERENCES a, whole a, n int);
CREATE TABLE c (id int REFERENCES b, a_id int REFERENCES a, moods s.moods, "values" s.mood[] UNIQUE, p pair);
CREATE UNIQUE INDEX a_code ON a (code);
CREATE TABLE d (code int REFERENCES a (code));
CREATE TRIGGER t AFTER INSERT ON a EXECUTE FUNCTION suppress_redundant_updates_trigger();
DROP INDEX CONCURRENTLY IF EXISTS nope;
DROP INDEX a_code CASCADE;
DROP TYPE s.mood CASCADE;
DROP TABLE a CASCADE;

-- Two tables that refer to each other, without CASCADE.
CREATE TABLE left_side (id int PRIMARY KEY, r int);
CREATE TABLE right_side (id int PRIMARY KEY, l int REFERENCES left_side);
ALTER TABLE left_side ADD FOREIGN KEY (r) REFERENCES right_side;
DROP TABLE left_side, right_side;
CREATE TABLE left_side (id int PRIMARY KEY);
DROP TABLE IF EXISTS nope, left_side RESTRICT;

-- Partitions go with their parent.
CREATE TABLE logs (id int PRIMARY KEY) PARTITION BY RANGE (id);
CREATE TABLE logs_1 PARTITION OF logs FOR VALUES FROM (1) TO (9) PARTITION BY RANGE (id);
CREATE TABLE logs_1_a PARTITION OF logs_1 FOR VALUES FROM (1) TO (2);
CREATE TABLE logs_2 PARTITION OF logs FOR VALUES FROM (9) TO (10);
DROP TABLE logs_2;
DROP TABLE logs;
CREATE TABLE logs_1 (id int);

CREATE DOMAIN positive AS int CHECK (VALUE > 0);
CREATE DOMAIN very_positive AS positive;
DROP DOMAIN very_positive, positive;
DROP TYPE IF EXISTS nope;
CREATE TYPE span AS RANGE (subtype = int4);
DROP TYPE span;

-- Listed objects.
CREATE VIEW v AS SELECT 1 AS one;
CREATE VIEW w AS SELECT 1 AS one;
CREATE MATERIALIZED VIEW mv AS SELECT 1 AS one;
CREATE INDEX mv_one ON mv (one);
CREATE FUNCTION f(int) RETURNS int LANGUAGE sql AS 'SELECT 1';
CREATE FUNCTION g(int) RETURNS int LANGUAGE sql AS 'SELECT 1';
CREATE FUNCTION g(text) RETURNS int LANGUAGE sql AS 'SELECT 1';
CREATE FUNCTION h() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NEW; END $$;
CREATE TRIGGER t1 BEFORE INSERT ON b EXECUTE FUNCTION h();
CREATE TRIGGER t2 BEFORE INSERT ON c EXECUTE FUNCTION h();
CREATE TRIGGER t3 INSTEAD OF INSERT ON w FOR EACH ROW EXECUTE FUNCTION h();
CREATE POLICY p ON b;
CREATE RULE r AS ON INSERT TO b DO NOTHING;
CREATE SEQUENCE seq;
DROP TRIGGER t1 ON b;
DROP TRIGGER IF EXISTS nope ON b;
DROP POLICY p ON b;
DROP RULE r ON b;
DROP VIEW v, w;
DROP MATERIALIZED VIEW mv CASCADE;
DROP FUNCTION f(int), g(int);
DROP FUNCTION h CASCADE;
DROP SEQUENCE seq;

-- Everything in a schema goes with it.
CREATE TYPE s.other AS ENUM ('x');
CREATE TABLE s.t (id int PRIMARY KEY);
CREATE INDEX ON s.t (id);
CREATE VIEW s.v AS SELECT 1 AS one;
CREATE FUNCTION s.f() RETURNS int LANGUAGE sql AS 'SELECT 1';
CREATE TABLE stays (id int REFERENCES s.t, o s.other, n int);
CREATE SCHEMA empty;
DROP SCHEMA empty, s CASCADE;
DROP SCHEMA IF EXISTS s;
CREATE SCHEMA s;
CREATE TABLE s.t (id int);

-- CASCADE can drop something that is only listed.
CREATE TABLE base (id int PRIMARY KEY);
CREATE VIEW on_base AS SELECT id FROM base;
CREATE TABLE child (extra int) INHERITS (base);
DROP TABLE base CASCADE;
CREATE TABLE on_base (id int);
ALTER TABLE b ADD COLUMN gone int;
CREATE VIEW on_b AS SELECT gone FROM b;
ALTER TABLE b DROP COLUMN gone CASCADE;
CREATE INDEX ON b (n);
CREATE TABLE copied (LIKE b INCLUDING ALL);
DROP INDEX copied_n_idx;
