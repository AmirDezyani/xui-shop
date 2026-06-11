import { setRestartRequired } from "../lib/restart";

export class ApiError extends Error {
  status: number;
  retryAfterSec?: number;

  constructor(status: number, message: string, retryAfterSec?: number) {
    super(message);
    this.status = status;
    this.retryAfterSec = retryAfterSec;
  }
}

// request drives every API call: same-origin cookies, JSON in/out,
// {error} body parsing, and restart_required interception so the
// banner needs zero per-page code.
export async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const init: RequestInit = { method, credentials: "same-origin" };
  if (body !== undefined) {
    init.headers = { "Content-Type": "application/json" };
    init.body = JSON.stringify(body);
  }
  const res = await fetch(path, init);

  if (res.status === 204) {
    return undefined as T;
  }

  let parsed: unknown = undefined;
  const text = await res.text();
  if (text) {
    try {
      parsed = JSON.parse(text);
    } catch {
      // non-JSON error page (proxy etc.) — fall through with raw text
    }
  }

  if (!res.ok) {
    const msg =
      parsed && typeof parsed === "object" && "error" in parsed
        ? String((parsed as { error: unknown }).error)
        : text || res.statusText;
    const retryAfter = Number(res.headers.get("Retry-After"));
    throw new ApiError(res.status, msg, Number.isFinite(retryAfter) && retryAfter > 0 ? retryAfter : undefined);
  }

  if (parsed && typeof parsed === "object" && "restart_required" in parsed) {
    const v = (parsed as { restart_required: unknown }).restart_required;
    if (typeof v === "boolean") setRestartRequired(v);
  }
  return parsed as T;
}

export const get = <T>(path: string) => request<T>("GET", path);
export const post = <T>(path: string, body?: unknown) => request<T>("POST", path, body ?? {});
export const put = <T>(path: string, body: unknown) => request<T>("PUT", path, body);
export const del = <T>(path: string) => request<T>("DELETE", path);

// qs builds a query string, dropping empty/zero-ish values.
export function qs(params: Record<string, string | number | undefined>): string {
  const sp = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v === undefined || v === "" || v === 0) continue;
    sp.set(k, String(v));
  }
  const s = sp.toString();
  return s ? `?${s}` : "";
}
