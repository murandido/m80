-- Reverses 000097. The cancelled lines go back to showing only what the sale still holds.
ALTER TABLE issuances DROP COLUMN IF EXISTS received_at_cancellation_cents;
