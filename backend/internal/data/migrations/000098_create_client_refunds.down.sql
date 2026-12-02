-- Reverses 000098. Refunds are forgotten, so the credit they had taken off comes back:
-- take a dump first (make db-backup) if any were recorded.
DROP TABLE IF EXISTS client_refunds;
