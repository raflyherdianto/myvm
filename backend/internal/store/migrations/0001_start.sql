-- +goose Up

-- MyVM has one admin.
CREATE TABLE admin (
    id            smallint PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    username      text NOT NULL,
    password_hash text NOT NULL,
    totp_secret   bytea NOT NULL, -- encrypted with the hub's key
    totp_step     bigint NOT NULL DEFAULT 0, -- last used code, so that no code works twice
    updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE trusted_device (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    token_hash   bytea NOT NULL UNIQUE,
    label        text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE session (
    token_hash   bytea PRIMARY KEY,
    device_id    uuid NOT NULL REFERENCES trusted_device ON DELETE CASCADE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL
);
CREATE INDEX session_device ON session (device_id);

-- Failed logins, counted per network ("ip:...") or per trusted device ("device:...").
CREATE TABLE login_block (
    source        text PRIMARY KEY,
    fails         integer NOT NULL DEFAULT 0,
    level         integer NOT NULL DEFAULT 0,
    last_try_at   timestamptz NOT NULL DEFAULT now(),
    blocked_until timestamptz,
    permanent     boolean NOT NULL DEFAULT false
);

CREATE TABLE vm (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name            text NOT NULL UNIQUE,
    note            text NOT NULL DEFAULT '',
    tag             integer NOT NULL, -- shape and colour of its key tag
    is_hub          boolean NOT NULL DEFAULT false,
    ceiling         text NOT NULL DEFAULT 'monitor' CHECK (ceiling IN ('monitor', 'control', 'terminal')),
    credential_hash bytea UNIQUE, -- NULL means revoked
    created_at      timestamptz NOT NULL DEFAULT now(),
    last_seen_at    timestamptz
);
CREATE UNIQUE INDEX vm_one_hub ON vm (is_hub) WHERE is_hub;

-- One-time tokens for adding a VM.
CREATE TABLE enrolment (
    token_hash bytea PRIMARY KEY,
    name       text NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL
);

CREATE TABLE audit (
    id      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at      timestamptz NOT NULL DEFAULT now(),
    action  text NOT NULL,
    subject text NOT NULL DEFAULT '',
    vm      text,
    device  text NOT NULL DEFAULT '',
    ip      text NOT NULL DEFAULT '',
    ok      boolean NOT NULL DEFAULT true
);
CREATE INDEX audit_at ON audit (at DESC);

-- The hub works with an account that cannot change the structure and cannot rewrite history.
GRANT SELECT, INSERT, UPDATE, DELETE ON admin, trusted_device, session, login_block, vm, enrolment TO myvm_app;
GRANT SELECT, INSERT ON audit TO myvm_app;

-- +goose Down
DROP TABLE audit, enrolment, vm, login_block, session, trusted_device, admin;
