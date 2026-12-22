-- +goose Up
CREATE SCHEMA billing;

-- One invoice per user and month.
CREATE TABLE billing.invoices (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES core.users(id),
    month DATE NOT NULL,
    amount INTEGER NOT NULL CHECK (amount >= 0),
    UNIQUE (user_id, month)
);
CREATE INDEX idx_invoices_month ON billing.invoices(month);

-- +goose Down
DROP TABLE billing.invoices;
DROP SCHEMA billing;
