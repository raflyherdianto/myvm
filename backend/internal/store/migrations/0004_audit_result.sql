-- +goose Up
-- An action is written down before it is sent, and its result afterwards in a row of its own.
-- That way nothing is missing when MyVM restarts halfway, and history is still never changed.
ALTER TABLE audit
    ADD COLUMN asked boolean NOT NULL DEFAULT false, -- sent, result not known yet
    ADD COLUMN about bigint REFERENCES audit (id);   -- the row this one is the result of
CREATE UNIQUE INDEX audit_about ON audit (about) WHERE about IS NOT NULL;

-- +goose Down
DELETE FROM audit WHERE asked;
DROP INDEX audit_about;
ALTER TABLE audit DROP COLUMN about, DROP COLUMN asked;
