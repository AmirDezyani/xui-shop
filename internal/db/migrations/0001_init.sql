-- Initial schema. Mirrors BUILD_SPEC.md §5.
--
-- Money rule: every column whose name ends in `_micro_usdt` is an integer
-- in micro-USDT (1 USDT = 1_000_000). Each ChainWatcher normalises its
-- chain's raw decimals to micro-USDT before the order layer sees a value.
--
-- This file targets SQLite. When we add Postgres we duplicate the file
-- with `_pg.sql` and the migration runner picks one per driver.

-- The single operator (set at install). One row.
CREATE TABLE operator (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    username      TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,        -- argon2id
    created_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Global settings (one row, id=1). Network/wallet config moved to payment_networks.
CREATE TABLE settings (
    id                  INTEGER PRIMARY KEY CHECK (id = 1),
    bot_token           TEXT,
    bot_username        TEXT,
    xui_base_url        TEXT,
    xui_username        TEXT,
    xui_password        TEXT,
    xui_inbound_id      INTEGER,
    xui_sub_port        INTEGER NOT NULL DEFAULT 2096,
    xui_sub_path        TEXT    NOT NULL DEFAULT '/user/',
    trial_enabled       INTEGER NOT NULL DEFAULT 1,    -- bool
    trial_gb            INTEGER NOT NULL DEFAULT 1,
    trial_days          INTEGER NOT NULL DEFAULT 3,
    trial_once_per_user INTEGER NOT NULL DEFAULT 1,    -- bool
    currency_label      TEXT    NOT NULL DEFAULT 'USDT',
    payment_window_min  INTEGER NOT NULL DEFAULT 30,
    updated_at          TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
INSERT INTO settings (id) VALUES (1);

-- One row per payment network the operator enables. Multi-chain core.
CREATE TABLE payment_networks (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    code             TEXT    NOT NULL UNIQUE,           -- 'TRC20' | 'BEP20' | ...
    display_name     TEXT    NOT NULL,
    asset            TEXT    NOT NULL DEFAULT 'USDT',
    wallet_address   TEXT    NOT NULL DEFAULT '',       -- operator fills in dashboard
    contract_address TEXT    NOT NULL,
    decimals         INTEGER NOT NULL,                  -- 6 for TRC-20, 18 for BEP-20
    required_confs   INTEGER NOT NULL DEFAULT 19,
    rpc_url          TEXT,
    api_key          TEXT,
    poll_seconds     INTEGER NOT NULL DEFAULT 20,
    enabled          INTEGER NOT NULL DEFAULT 1,        -- bool
    sort_order       INTEGER NOT NULL DEFAULT 0,
    created_at       TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Seed TRC-20 row. Operator supplies wallet_address + api_key in the dashboard.
INSERT INTO payment_networks
    (code, display_name, asset, contract_address, decimals, required_confs, rpc_url, poll_seconds, enabled, sort_order)
VALUES
    ('TRC20', 'USDT (Tron / TRC-20)', 'USDT',
     'TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t', 6, 19,
     'https://api.trongrid.io', 20, 0, 0);
-- enabled=0 until the operator pastes a wallet address and TronGrid API key.

-- Subscription plans the operator defines.
CREATE TABLE plans (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    name              TEXT    NOT NULL,
    days              INTEGER NOT NULL,                 -- 0 = unlimited
    gb                INTEGER NOT NULL,                 -- 0 = unlimited
    device_limit      INTEGER NOT NULL DEFAULT 1,       -- maps to limitIp
    price_micro_usdt  INTEGER NOT NULL,
    sort_order        INTEGER NOT NULL DEFAULT 0,
    enabled           INTEGER NOT NULL DEFAULT 1,
    created_at        TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Telegram users.
CREATE TABLE users (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    tg_id         INTEGER NOT NULL UNIQUE,
    tg_username   TEXT,
    language      TEXT NOT NULL DEFAULT 'fa',
    trial_claimed INTEGER NOT NULL DEFAULT 0,
    created_at    TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Orders: one per purchase attempt.
CREATE TABLE orders (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id             INTEGER NOT NULL REFERENCES users(id),
    plan_id             INTEGER NOT NULL REFERENCES plans(id),
    network_id          INTEGER NOT NULL REFERENCES payment_networks(id),
    status              TEXT    NOT NULL,    -- pending|paid|provisioned|expired|failed
    price_micro_usdt    INTEGER NOT NULL,
    expected_micro_usdt INTEGER NOT NULL,    -- unique per-order matching amount
    pay_to_address      TEXT    NOT NULL,    -- snapshot at order time
    tx_hash             TEXT,
    paid_at             TIMESTAMP,
    expires_at          TIMESTAMP NOT NULL,
    created_at          TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Uniqueness of the matching amount is scoped PER NETWORK. The same
-- amount can be pending on two chains simultaneously without colliding.
CREATE UNIQUE INDEX orders_pending_amount_per_network_uniq
    ON orders(network_id, expected_micro_usdt)
    WHERE status = 'pending';

CREATE INDEX orders_status_idx       ON orders(status);
CREATE INDEX orders_user_id_idx      ON orders(user_id);
CREATE INDEX orders_expires_at_idx   ON orders(expires_at) WHERE status = 'pending';

-- Configs issued to users (trial or paid).
CREATE TABLE configs (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id     INTEGER NOT NULL REFERENCES users(id),
    order_id    INTEGER REFERENCES orders(id),   -- null for trial
    kind        TEXT    NOT NULL,                -- trial|paid
    xui_email   TEXT    NOT NULL UNIQUE,         -- tg{tg_id}_{rand}
    xui_uuid    TEXT    NOT NULL,
    sub_id      TEXT,
    vless_link  TEXT    NOT NULL,
    expiry_time INTEGER,                         -- ms epoch (matches 3x-ui)
    total_gb    INTEGER,
    created_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX configs_user_id_idx ON configs(user_id);

-- Seen on-chain transactions, for idempotency. PK scoped per network
-- because tx hashes are not globally unique across chains.
CREATE TABLE seen_tx (
    network_id        INTEGER NOT NULL REFERENCES payment_networks(id),
    tx_hash           TEXT    NOT NULL,
    to_address        TEXT    NOT NULL,
    amount_micro_usdt INTEGER NOT NULL,           -- already normalised
    block_ts          INTEGER NOT NULL,
    processed_at      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (network_id, tx_hash)
);

-- Dashboard sessions (HttpOnly cookie holds the opaque ID).
CREATE TABLE sessions (
    id          TEXT    PRIMARY KEY,             -- random opaque token
    operator_id INTEGER NOT NULL REFERENCES operator(id),
    created_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    expires_at  TIMESTAMP NOT NULL,
    user_agent  TEXT,
    ip          TEXT
);
CREATE INDEX sessions_operator_id_idx ON sessions(operator_id);
CREATE INDEX sessions_expires_at_idx  ON sessions(expires_at);
