-- The index of a key and its constraint have one name.
CREATE TABLE t (id int PRIMARY KEY, a int UNIQUE, b int);
CREATE INDEX t_b ON t (b);
ALTER INDEX t_b RENAME TO t_b_new;
ALTER INDEX t_pkey RENAME TO t_key;
ALTER TABLE t RENAME CONSTRAINT t_a_key TO t_a_unique;
ALTER INDEX t_a_unique RENAME TO t_a_again;
ALTER INDEX IF EXISTS missing RENAME TO other;
ALTER TABLE t_b_new RENAME TO t_b_last;
CREATE INDEX t_b ON t (b);

CREATE TYPE mood AS ENUM ('ok', 'bad');
CREATE TABLE feelings (m mood DEFAULT 'bad', n mood[], note text DEFAULT 'bad day', d mood DEFAULT 'bad'::mood);
ALTER TYPE mood ADD VALUE 'first' BEFORE 'ok';
ALTER TYPE mood ADD VALUE 'meh' AFTER 'ok';
ALTER TYPE mood ADD VALUE 'it''s last';
ALTER TYPE mood ADD VALUE IF NOT EXISTS 'ok' BEFORE 'first';
ALTER TYPE mood RENAME VALUE 'meh' TO 'so so';
ALTER TABLE feelings ALTER COLUMN d DROP DEFAULT;
ALTER TYPE mood RENAME TO feeling;
CREATE TYPE mood AS (x int, y feeling);

CREATE SCHEMA s;
ALTER TYPE feeling SET SCHEMA s; ALTER TYPE s.feeling SET SCHEMA s;
ALTER TYPE mood ADD ATTRIBUTE z numeric(4, 1), DROP ATTRIBUTE x, ALTER ATTRIBUTE y TYPE s.feeling[], ADD ATTRIBUTE x text CASCADE, DROP ATTRIBUTE IF EXISTS nope;
ALTER TYPE mood RENAME ATTRIBUTE z TO zz;
ALTER TYPE mood ALTER ATTRIBUTE zz SET DATA TYPE bigint;
ALTER TYPE mood ADD ATTRIBUTE c text COLLATE "C";
ALTER TYPE mood OWNER TO postgres;

CREATE DOMAIN positive AS int NOT NULL DEFAULT 1 CHECK (VALUE > 0);
CREATE TABLE amounts (p positive);
ALTER DOMAIN positive DROP NOT NULL;
ALTER DOMAIN positive DROP DEFAULT;
ALTER DOMAIN positive ADD CHECK (VALUE < 9);
ALTER DOMAIN positive ADD CONSTRAINT odd CHECK (VALUE % 2 = 1) NOT VALID;
ALTER DOMAIN positive VALIDATE CONSTRAINT odd;
ALTER DOMAIN positive RENAME CONSTRAINT odd TO is_odd;
ALTER DOMAIN positive DROP CONSTRAINT positive_check;
ALTER DOMAIN positive DROP CONSTRAINT IF EXISTS nope;
ALTER DOMAIN positive ADD CHECK (VALUE <> 5);
ALTER DOMAIN positive ADD CHECK (VALUE <> 7);
ALTER DOMAIN positive SET DEFAULT 3;
ALTER DOMAIN positive SET NOT NULL;
ALTER DOMAIN positive RENAME TO above_zero;
ALTER DOMAIN above_zero SET SCHEMA s;
ALTER TYPE s.above_zero RENAME TO above;


CREATE TABLE s.parent (id int PRIMARY KEY, f s.feeling, whole t);
CREATE TABLE s.child (id int REFERENCES s.parent, whole s.parent);
CREATE VIEW s.v AS SELECT 1 AS one;
ALTER SCHEMA s RENAME TO renamed;
ALTER TABLE renamed.child ADD COLUMN b renamed.feeling, ADD FOREIGN KEY (id) REFERENCES renamed.parent;
CREATE SCHEMA s;
CREATE TABLE s.parent (id int);
CREATE VIEW s.v AS SELECT 1 AS one;


CREATE MATERIALIZED VIEW mv AS SELECT 1 AS one;
ALTER MATERIALIZED VIEW mv RENAME TO mv2;
ALTER VIEW s.v SET SCHEMA public;
CREATE SEQUENCE seq;
ALTER SEQUENCE seq RENAME TO seq2;
ALTER SEQUENCE seq2 RESTART WITH 5;
CREATE TYPE span AS RANGE (subtype = int4);
ALTER TYPE span RENAME TO span2;
CREATE TABLE mv (id int, s span2);
CREATE INDEX ON mv2 (one);

CREATE DOMAIN with_default AS int DEFAULT 1;
CREATE DOMAIN same_default AS with_default;
