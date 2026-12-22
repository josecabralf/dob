-- +goose Up
CREATE SCHEMA support;

-- Tickets outlive the user who opened them, so user_id has no foreign key.
CREATE TABLE support.tickets (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id UUID NOT NULL,
    body TEXT NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL
);

-- +goose Down
DROP TABLE support.tickets;
DROP SCHEMA support;
