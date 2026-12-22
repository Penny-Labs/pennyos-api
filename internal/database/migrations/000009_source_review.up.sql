BEGIN;

-- Declining a proposed match frees the statement reference. Keep the
-- existing workspace policy and never delete a confirmed financial source.
CREATE POLICY decline_proposal ON pennyos.account_sources AS RESTRICTIVE
    FOR DELETE USING (NOT verified);
GRANT DELETE ON pennyos.account_sources TO pennyos_runtime;

COMMIT;
