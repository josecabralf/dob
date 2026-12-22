-- File header, attached to nothing.

-- Table note
-- on two lines.
CREATE TABLE t (
    a INT, -- trailing a
    -- above b
    b NUMERIC(10, 2) NOT NULL, -- trailing b
    c TEXT, -- trailing c

    -- detached, blank line follows

    d TEXT,
    CHECK (a > 0), -- trailing check
    e TEXT -- trailing e, no comma
);
-- history of a rename
ALTER TABLE t RENAME COLUMN d TO dd;
-- note for f
ALTER TABLE t ADD COLUMN f INT;
COMMENT ON COLUMN t.c IS 'from COMMENT ON';
COMMENT ON TABLE t IS 'table from COMMENT ON';
