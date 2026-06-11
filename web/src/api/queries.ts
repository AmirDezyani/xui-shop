// Every TanStack Query hook + key in one place. Mutations invalidate
// their resource keys; the restart banner rides the client layer.
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { del, get, post, put, qs } from "./client";
import type {
  ConfigItem,
  Network,
  NetworkUpsert,
  OrderItem,
  Page,
  Plan,
  PlanUpsert,
  SettingsResponse,
  SettingsUpdate,
  Stats,
  StatusResponse,
  TestResult,
  TxItem,
  UserItem,
  XUITestResponse,
} from "./types";

// ----- auth -----

export function useLogin() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { username: string; password: string }) => post<void>("/api/login", body),
    onSuccess: () => qc.clear(),
  });
}

export function useLogout() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => post<void>("/api/logout"),
    onSettled: () => qc.clear(),
  });
}

export function useMe() {
  return useQuery({
    queryKey: ["me"],
    queryFn: () => get<{ username: string }>("/api/me"),
    retry: false,
  });
}

export function useChangePassword() {
  return useMutation({
    mutationFn: (body: { current_password: string; new_password: string }) =>
      post<void>("/api/operator/password", body),
  });
}

export function useRestartApp() {
  return useMutation({
    mutationFn: () => post<{ status: string }>("/api/restart"),
  });
}

// ----- status / stats -----

export function useStatus() {
  return useQuery({
    queryKey: ["status"],
    queryFn: () => get<StatusResponse>("/api/status"),
    refetchInterval: 30_000,
  });
}

export function useStats() {
  return useQuery({
    queryKey: ["stats"],
    queryFn: () => get<Stats>("/api/stats"),
    refetchInterval: 30_000,
  });
}

// ----- settings -----

export function useSettings() {
  return useQuery({
    queryKey: ["settings"],
    queryFn: () => get<SettingsResponse>("/api/settings"),
  });
}

export function useSaveSettings() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: SettingsUpdate) => put<SettingsResponse>("/api/settings", body),
    onSuccess: (data) => qc.setQueryData(["settings"], data),
  });
}

export function useTestXUI() {
  return useMutation({
    mutationFn: (body: { base_url: string; username: string; password: string }) =>
      post<XUITestResponse>("/api/test/xui", body),
  });
}

export function useInbounds(enabled: boolean) {
  return useQuery({
    queryKey: ["inbounds"],
    queryFn: () => get<XUITestResponse>("/api/inbounds"),
    enabled,
    retry: false,
  });
}

// ----- plans -----

export function usePlans() {
  return useQuery({ queryKey: ["plans"], queryFn: () => get<Plan[]>("/api/plans") });
}

export function useSavePlan() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id?: number; body: PlanUpsert }) =>
      id ? put<Plan>(`/api/plans/${id}`, body) : post<Plan>("/api/plans", body),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["plans"] }),
  });
}

export function useDeletePlan() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => del<void>(`/api/plans/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["plans"] }),
  });
}

// ----- networks -----

export function useNetworks() {
  return useQuery({ queryKey: ["networks"], queryFn: () => get<Network[]>("/api/networks") });
}

export function useNetworkCodes() {
  return useQuery({
    queryKey: ["network-codes"],
    queryFn: () => get<{ codes: string[] }>("/api/network-codes"),
  });
}

export function useSaveNetwork() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id?: number; body: NetworkUpsert }) =>
      id ? put<Network>(`/api/networks/${id}`, body) : post<Network>("/api/networks", body),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["networks"] }),
  });
}

export function useDeleteNetwork() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => del<void>(`/api/networks/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["networks"] }),
  });
}

export function useTestNetwork() {
  return useMutation({
    mutationFn: (id: number) => post<TestResult>(`/api/test/network/${id}`),
  });
}

// ----- reads -----

export interface UsersParams {
  page: number;
  q: string;
}

export function useUsers(p: UsersParams) {
  return useQuery({
    queryKey: ["users", p],
    queryFn: () => get<Page<UserItem>>(`/api/users${qs({ page: p.page, q: p.q })}`),
    placeholderData: (prev) => prev,
  });
}

export interface OrdersParams {
  page: number;
  status?: string;
  networkId?: number;
  userId?: number;
  perPage?: number;
}

export function useOrders(p: OrdersParams, enabled = true) {
  return useQuery({
    queryKey: ["orders", p],
    queryFn: () =>
      get<Page<OrderItem>>(
        `/api/orders${qs({ page: p.page, status: p.status, network_id: p.networkId, user_id: p.userId, per_page: p.perPage })}`,
      ),
    enabled,
    placeholderData: (prev) => prev,
  });
}

export interface ConfigsParams {
  page: number;
  userId?: number;
  kind?: string;
  perPage?: number;
}

export function useConfigs(p: ConfigsParams, enabled = true) {
  return useQuery({
    queryKey: ["configs", p],
    queryFn: () =>
      get<Page<ConfigItem>>(
        `/api/configs${qs({ page: p.page, user_id: p.userId, kind: p.kind, per_page: p.perPage })}`,
      ),
    enabled,
    placeholderData: (prev) => prev,
  });
}

export function useRevokeConfig() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: number) => del<unknown>(`/api/configs/${id}`),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["configs"] });
      qc.invalidateQueries({ queryKey: ["stats"] });
    },
  });
}

export interface TxParams {
  page: number;
  networkId?: number;
}

export function useTransactions(p: TxParams, enabled = true) {
  return useQuery({
    queryKey: ["transactions", p],
    queryFn: () => get<Page<TxItem>>(`/api/transactions${qs({ page: p.page, network_id: p.networkId })}`),
    enabled,
    placeholderData: (prev) => prev,
  });
}
