-- Existing clients received a cookie with the full session lifetime.
ALTER TABLE pennyos.sessions ADD COLUMN persistent boolean NOT NULL DEFAULT true;
