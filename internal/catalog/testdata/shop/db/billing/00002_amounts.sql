-- +goose Up
ALTER TABLE billing.invoices RENAME COLUMN amount TO amount_cents;
ALTER TABLE billing.invoices ALTER COLUMN amount_cents TYPE BIGINT;
ALTER TABLE billing.invoices DROP CONSTRAINT invoices_user_id_fkey;
ALTER TABLE billing.invoices
    ADD CONSTRAINT invoices_user_id_fkey FOREIGN KEY (user_id) REFERENCES core.users(id) ON DELETE CASCADE;
-- Set when the payment provider confirms. NULL means unpaid.
ALTER TABLE billing.invoices ADD COLUMN paid_at TIMESTAMP WITH TIME ZONE;
CREATE INDEX idx_invoices_unpaid ON billing.invoices(user_id) WHERE paid_at IS NULL;
CREATE VIEW billing.unpaid AS SELECT id, user_id FROM billing.invoices WHERE paid_at IS NULL;

-- +goose Down
DROP VIEW billing.unpaid;
