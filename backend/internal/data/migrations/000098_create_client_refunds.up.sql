-- Money the agency handed back to a client out of their credit.
--
-- A cancelled, paid ticket turns into the client's credit, and until now the only way for
-- that credit to shrink was to be spent on another ticket. A refund is the other way out:
-- the operator gave the money back, so it stops being credit.
--
-- A separate table on purpose. It cannot be a sale_payments line: the client replay treats
-- own lines as payments and rebuilds the derived ones, so a refund there would turn back
-- into credit or reopen other sales. It cannot be a negative client_payments row either:
-- the spreading and the history both read those as money coming in. The credit is always
-- derived (internal/sale.CreditOf), so one more term that subtracts the active refunds is
-- all the replay needs to know about them: it does not read this table at all.
--
-- sale_id says which cancelled line the money came from. It is informational: it lets the
-- line read "devolvido" and has no effect on any balance.
--
-- Additive: a new table, nothing existing changes meaning.
CREATE TABLE client_refunds (
    id            UUID                     NOT NULL DEFAULT gen_random_uuid(),
    client_id     UUID                     NOT NULL,
    sale_id       UUID                     NULL,
    amount_cents  INTEGER                  NOT NULL,
    paid_on       DATE                     NOT NULL,
    note          TEXT                     NULL,
    created_by_id UUID                     NOT NULL,
    created_at    TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    -- Undoing keeps the row, like client_payments: the history shows what happened.
    deleted_at    TIMESTAMP WITH TIME ZONE NULL,
    deleted_by_id UUID                     NULL,
    CONSTRAINT client_refunds_pkey PRIMARY KEY (id),
    CONSTRAINT client_refunds_amount_positive CHECK (amount_cents > 0),
    -- RESTRICT: deleting a client must not erase the record of money that left.
    CONSTRAINT client_refunds_client_fk
        FOREIGN KEY (client_id) REFERENCES clients(id) ON DELETE RESTRICT,
    CONSTRAINT client_refunds_sale_fk
        FOREIGN KEY (sale_id) REFERENCES sales(id) ON DELETE SET NULL,
    CONSTRAINT client_refunds_created_by_fk
        FOREIGN KEY (created_by_id) REFERENCES users(id) ON DELETE RESTRICT,
    CONSTRAINT client_refunds_deleted_by_fk
        FOREIGN KEY (deleted_by_id) REFERENCES users(id) ON DELETE RESTRICT
);

CREATE INDEX idx_client_refunds_client ON client_refunds (client_id);
CREATE INDEX idx_client_refunds_sale ON client_refunds (sale_id) WHERE sale_id IS NOT NULL;
