BEGIN;

ALTER TABLE pennyos.accounts
    ADD COLUMN institution text CHECK (length(institution) BETWEEN 1 AND 120);
GRANT UPDATE (institution) ON pennyos.accounts TO pennyos_runtime;

COMMIT;
