-- When the API should try an Azul login again on its own.
--
-- A connect that fails for a reason outside the account (the airline pushing back on automated
-- logins, the login queue full, the login service down) says nothing about the password, yet until
-- now it left the account stuck: the panel said "try again in 15 minutes" and nothing ever did.
-- The sync loop now picks these accounts up again, one at a time and spaced out, from this
-- column. NULL means no automatic retry is due: a connected account, one whose password was
-- refused (retrying a wrong password is how an Azul account gets locked), or one never tried.
--
-- Additive: a nullable column. The backfill only schedules a retry for the accounts whose last
-- recorded failure was one of those outside reasons, matched on the messages the API itself
-- wrote (internal/azulsync.ConnectFailureMessage, plus the older wording from before it).
ALTER TABLE azul_sync_state ADD COLUMN login_retry_at TIMESTAMPTZ;

UPDATE azul_sync_state
SET login_retry_at = now()
WHERE detail LIKE '%barrando logins automáticos%'
   OR detail LIKE '%muitos logins na fila%'
   OR detail LIKE '%serviço de login da Azul não respondeu%'
   OR detail LIKE '%portal timed out%';
