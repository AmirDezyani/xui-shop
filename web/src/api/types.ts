// Mirrors the Go API contracts in internal/api/*.go — the single sync
// point between SPA and server. Money fields are int64 micro-USDT as
// JSON numbers; timestamps are RFC3339 strings except expiry_time
// (ms epoch, 0 = never).

export interface Page<T> {
  items: T[];
  total: number;
  page: number;
  per_page: number;
}

// GET/PUT /api/settings (internal/api/settings_handlers.go)
export interface SettingsResponse {
  bot_username: string;
  xui_base_url: string;
  xui_username: string;
  xui_inbound_id: number;
  xui_sub_url: string;
  xui_sub_path: string;
  trial_enabled: boolean;
  trial_gb: number;
  trial_days: number;
  trial_once_per_user: boolean;
  currency_label: string;
  payment_window_min: number;
  support_contact: string;
  admin_tg_id: number;
  bot_token_set: boolean;
  bot_token_hint: string;
  xui_password_set: boolean;
  restart_required: boolean;
}

export interface SettingsUpdate {
  bot_username: string;
  xui_base_url: string;
  xui_username: string;
  xui_inbound_id: number;
  xui_sub_url: string;
  xui_sub_path: string;
  trial_enabled: boolean;
  trial_gb: number;
  trial_days: number;
  trial_once_per_user: boolean;
  currency_label: string;
  payment_window_min: number;
  support_contact: string;
  admin_tg_id: number;
  bot_token: string; // empty = keep stored
  xui_password: string; // empty = keep stored
}

// /api/plans
export interface Plan {
  id: number;
  name: string;
  days: number;
  gb: number;
  device_limit: number;
  price_micro_usdt: number;
  sort_order: number;
  enabled: boolean;
}

export type PlanUpsert = Omit<Plan, "id">;

// /api/networks
export interface Network {
  id: number;
  code: string;
  display_name: string;
  asset: string;
  wallet_address: string;
  contract_address: string;
  decimals: number;
  required_confs: number;
  rpc_url: string;
  poll_seconds: number;
  enabled: boolean;
  sort_order: number;
  api_key_set: boolean;
  api_key_hint: string;
}

export interface NetworkUpsert {
  code: string; // POST only; ignored on PUT
  display_name: string;
  asset: string;
  wallet_address: string;
  contract_address: string;
  decimals: number;
  required_confs: number;
  rpc_url: string;
  poll_seconds: number;
  enabled: boolean;
  sort_order: number;
  api_key: string; // empty = keep stored (PUT)
}

export interface TestResult {
  ok: boolean;
  detail?: string;
}

// /api/test/xui + /api/inbounds
export interface InboundInfo {
  id: number;
  remark: string;
  port: number;
  protocol: string;
  enable: boolean;
}

export interface XUITestResponse {
  ok: boolean;
  detail?: string;
  inbounds?: InboundInfo[];
}

// /api/users
export interface UserItem {
  id: number;
  tg_id: number;
  tg_username: string;
  language: string;
  trial_claimed: boolean;
  created_at: string;
  configs_count: number;
}

// /api/orders
export type OrderStatus = "pending" | "paid" | "provisioned" | "expired" | "failed";

export interface OrderItem {
  id: number;
  user_id: number;
  tg_id: number;
  tg_username: string;
  plan_id: number;
  plan_name: string;
  network_id: number;
  network_code: string;
  status: OrderStatus;
  price_micro_usdt: number;
  expected_micro_usdt: number;
  pay_to_address: string;
  tx_hash: string;
  paid_at: string | null;
  expires_at: string;
  created_at: string;
}

// /api/configs
export interface ConfigItem {
  id: number;
  user_id: number;
  tg_id: number;
  tg_username: string;
  order_id: number | null;
  kind: "trial" | "paid";
  xui_email: string;
  sub_id: string;
  vless_link: string;
  expiry_time: number; // ms epoch; 0 = never
  total_gb: number;
  created_at: string;
  revoked_at: string | null;
}

// /api/transactions
export interface TxItem {
  network_id: number;
  network_code: string;
  tx_hash: string;
  to_address: string;
  amount_micro_usdt: number;
  block_ts: number;
  processed_at: string;
  order_id: number | null;
  order_status: string;
}

// /api/stats
export interface RecentOrder {
  id: number;
  tg_id: number;
  tg_username: string;
  plan_name: string;
  network_code: string;
  price_micro_usdt: number;
  paid_at: string | null;
}

export interface Stats {
  revenue_today_micro_usdt: number;
  revenue_7d_micro_usdt: number;
  revenue_30d_micro_usdt: number;
  users_total: number;
  configs_active: number;
  orders_pending: number;
  trial_claimed_count: number;
  trial_converted_count: number;
  recent_orders: RecentOrder[];
}

// /api/status
export interface SubsystemStatus {
  state: "running" | "not_configured" | "disabled" | "error";
  detail: string;
}

export interface StatusResponse {
  mode: string;
  restart_required: boolean;
  /** true when a supervisor (Docker/systemd) revives the process — enables POST /api/restart */
  supervised: boolean;
  subsystems: Record<string, SubsystemStatus>;
}
