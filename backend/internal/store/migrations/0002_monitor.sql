-- +goose Up

-- The newest measurement, so that a disconnected VM still shows what is known about it.
ALTER TABLE vm ADD beat json;

-- Black box of every container stop, kept after the container itself is removed.
CREATE TABLE stop (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    vm_id        uuid NOT NULL REFERENCES vm ON DELETE CASCADE,
    key          text NOT NULL, -- chosen by the agent, so that a repeated delivery changes nothing
    container_id text NOT NULL,
    name         text NOT NULL,
    image        text NOT NULL,
    at           timestamptz NOT NULL,
    reason       text NOT NULL CHECK (reason IN ('oom', 'crash', 'done', 'outside', 'manual')),
    exit_code    integer NOT NULL,
    ram_limit_mb bigint,
    logs         json NOT NULL,
    ram          json NOT NULL,
    log_error    text NOT NULL DEFAULT '',
    UNIQUE (vm_id, key)
);
CREATE INDEX stop_container ON stop (vm_id, name, at DESC);
CREATE INDEX stop_at ON stop (at);

-- Average use per minute, in percent.
CREATE TABLE usage_minute (
    vm_id uuid NOT NULL REFERENCES vm ON DELETE CASCADE,
    at    timestamptz NOT NULL,
    cpu   real NOT NULL,
    ram   real NOT NULL,
    disk  real NOT NULL,
    PRIMARY KEY (vm_id, at)
);
CREATE INDEX usage_minute_at ON usage_minute (at);

GRANT SELECT, INSERT, UPDATE, DELETE ON stop, usage_minute TO myvm_app;

-- +goose Down
DROP TABLE usage_minute, stop;
ALTER TABLE vm DROP beat;
