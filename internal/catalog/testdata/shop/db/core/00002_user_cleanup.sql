-- +goose Up
CREATE EXTENSION IF NOT EXISTS citext;
ALTER TYPE core.user_status ADD VALUE 'invited' BEFORE 'active';
ALTER TABLE core.users RENAME COLUMN fullname TO display_name;
ALTER TABLE core.users DROP COLUMN legacy_ref;
ALTER TABLE core.users ADD COLUMN nickname CITEXT UNIQUE;

-- +goose Down
ALTER TABLE core.users DROP COLUMN nickname;
ALTER TABLE core.users ADD COLUMN legacy_ref TEXT;
ALTER TABLE core.users RENAME COLUMN display_name TO fullname;
