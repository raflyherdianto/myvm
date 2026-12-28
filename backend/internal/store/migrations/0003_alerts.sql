-- +goose Up

-- Average use per hour. n is how many minutes it was made of.
CREATE TABLE usage_hour (
    vm_id uuid NOT NULL REFERENCES vm ON DELETE CASCADE,
    at    timestamptz NOT NULL,
    cpu   real NOT NULL,
    ram   real NOT NULL,
    disk  real NOT NULL,
    n     smallint NOT NULL,
    PRIMARY KEY (vm_id, at)
);

CREATE TABLE setting (
    id             smallint PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    lang           text NOT NULL DEFAULT 'en' CHECK (lang IN ('en', 'id')), -- of the messages
    telegram_on    boolean NOT NULL DEFAULT false,
    telegram_token bytea, -- this and both addresses are encrypted with the hub's key
    telegram_chat  text NOT NULL DEFAULT '',
    webhook_on     boolean NOT NULL DEFAULT false,
    webhook_url    bytea,
    heartbeat_url  bytea,
    limit_disk     smallint NOT NULL DEFAULT 85,
    limit_ram      smallint NOT NULL DEFAULT 90,
    limit_cpu      smallint NOT NULL DEFAULT 90,
    log_days       smallint NOT NULL DEFAULT 7
);
INSERT INTO setting DEFAULT VALUES;

CREATE TABLE alert (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    vm_id       uuid NOT NULL REFERENCES vm ON DELETE CASCADE,
    kind        text NOT NULL,
    subject     text NOT NULL, -- name of the container or the VM
    reason      text NOT NULL DEFAULT '',
    value       real,
    note        text NOT NULL DEFAULT '' CHECK (note IN ('', 'back', 'gone')), -- the container was started again or removed at once
    at          timestamptz NOT NULL,
    resolved_at timestamptz,
    told_at     timestamptz, -- when a message about it was made, NULL if it was kept quiet
    sent_to     text[] NOT NULL DEFAULT '{}',
    failed_to   text[] NOT NULL DEFAULT '{}'
);
CREATE UNIQUE INDEX alert_open ON alert (vm_id, kind, subject) WHERE resolved_at IS NULL;
CREATE INDEX alert_subject ON alert (vm_id, kind, subject, told_at DESC);

-- Messages that still have to be sent. They survive a restart and a broken connection.
CREATE TABLE notice (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    alert_id   bigint NOT NULL REFERENCES alert ON DELETE CASCADE,
    over       boolean NOT NULL, -- tells that the alert has ended
    channel    text NOT NULL,
    tries      integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL,
    next_at    timestamptz NOT NULL
);

-- Stops from before this version must not cause messages now.
ALTER TABLE stop ADD alerted boolean NOT NULL DEFAULT false;
UPDATE stop SET alerted = true;
CREATE INDEX stop_new ON stop (id) WHERE NOT alerted;

GRANT SELECT, INSERT, UPDATE, DELETE ON usage_hour, alert, notice TO myvm_app;
GRANT SELECT, UPDATE ON setting TO myvm_app;

-- +goose Down
ALTER TABLE stop DROP alerted;
DROP TABLE notice, alert, setting, usage_hour;
