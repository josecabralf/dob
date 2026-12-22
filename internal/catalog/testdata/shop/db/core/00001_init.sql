-- +goose Up
CREATE SCHEMA core;

-- Lower-cased before insert. Mirrored in internal/types/email.go.
CREATE DOMAIN core.EMAIL AS VARCHAR(255) CHECK (VALUE = LOWER(VALUE));

CREATE TYPE core.user_status AS ENUM ('active', 'blocked');

CREATE TABLE core.users (
    id UUID PRIMARY KEY,
    email core.EMAIL NOT NULL UNIQUE,
    status core.user_status NOT NULL DEFAULT 'active',
    -- Free-form, shown on invoices.
    fullname VARCHAR(255),
    legacy_ref TEXT,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL
);

-- +goose Down
DROP TABLE core.users;
DROP TYPE core.user_status;
DROP DOMAIN core.EMAIL;
DROP SCHEMA core;
