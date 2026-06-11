-- Phase 5: seed the BEP-20 (BSC) payment network, disabled until the
-- operator pastes a wallet address + Etherscan API key in the dashboard
-- and flips it on.
--
-- INSERT OR IGNORE: code is UNIQUE and an operator may have hand-created
-- a BEP20 row via the dashboard before this migration shipped — their
-- row (with wallet/key already set) must win over the seed.
INSERT OR IGNORE INTO payment_networks
    (code, display_name, asset, contract_address, decimals, required_confs, rpc_url, poll_seconds, enabled, sort_order)
VALUES
    ('BEP20', 'USDT (BSC / BEP-20)', 'USDT',
     '0x55d398326f99059fF775485246999027B3197955', 18, 15,
     'https://api.etherscan.io/v2/api', 20, 0, 1);
