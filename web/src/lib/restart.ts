// Server-authoritative "restart required" flag, surfaced as a sticky
// banner. The API client updates it from ANY response body carrying a
// restart_required boolean (PUT /api/settings, GET /api/settings,
// /api/status), so the banner appears after a restart-sensitive edit
// and clears on the first fetch after the process actually restarts.
// localStorage persistence keeps it across page reloads in between.
import { useSyncExternalStore } from "react";

const KEY = "restart_required";
let current = readStored();
const listeners = new Set<() => void>();

function readStored(): boolean {
  try {
    return localStorage.getItem(KEY) === "1";
  } catch {
    return false;
  }
}

export function setRestartRequired(v: boolean) {
  if (v === current) return;
  current = v;
  try {
    if (v) localStorage.setItem(KEY, "1");
    else localStorage.removeItem(KEY);
  } catch {
    // non-persistent storage: banner still works for this tab
  }
  listeners.forEach((l) => l());
}

export function useRestartRequired(): boolean {
  return useSyncExternalStore(
    (cb) => {
      listeners.add(cb);
      return () => listeners.delete(cb);
    },
    () => current,
  );
}
