import { useState } from "react";
import { useRestartApp, useStatus } from "../api/queries";
import { useT } from "../i18n";
import { useRestartRequired } from "../lib/restart";
import { ConfirmDialog } from "./ConfirmDialog";
import { Spinner } from "./Spinner";

// waitForComeback polls /api/health until the NEW process answers,
// then resolves so the caller can reload. Raw fetch (not the API
// client) — transient failures during the restart are expected, not
// errors. Three exits: first OK after a seen failure (clean signal),
// 15s of uninterrupted OKs (we missed the down-window between polls),
// or a 120s hard cap.
async function waitForComeback(): Promise<void> {
  const started = Date.now();
  let sawDown = false;
  for (;;) {
    if (Date.now() - started > 120_000) return;
    await new Promise((r) => setTimeout(r, 1000));
    try {
      const res = await fetch("/api/health", { cache: "no-store" });
      if (res.ok) {
        if (sawDown) return;
        if (Date.now() - started > 15_000) return;
      } else {
        sawDown = true;
      }
    } catch {
      sawDown = true;
    }
  }
}

// Sticky, server-authoritative restart banner. When the process runs
// under a supervisor (Docker/systemd — /api/status.supervised) it
// offers a one-click restart; otherwise it keeps the manual hint. The
// flag clears itself on the first fetch after a real restart.
export function RestartBanner() {
  const t = useT();
  const required = useRestartRequired();
  const status = useStatus();
  const restart = useRestartApp();
  const [confirming, setConfirming] = useState(false);
  const [restarting, setRestarting] = useState(false);

  if (!required) return null;

  const supervised = status.data?.supervised === true;

  if (restarting) {
    return (
      <div className="flex items-center gap-3 border-b border-warn/40 bg-warn/10 px-4 py-2 text-sm text-warn">
        <Spinner />
        {t("banner.restarting")}
      </div>
    );
  }

  return (
    <div className="flex flex-wrap items-center gap-3 border-b border-warn/40 bg-warn/10 px-4 py-2 text-sm text-warn">
      <span>
        {t("banner.restart")} {!supervised && t("banner.restart_manual_hint")}
      </span>
      {supervised && (
        <button
          type="button"
          onClick={() => setConfirming(true)}
          className="ms-auto rounded-md border border-warn/50 px-3 py-1 font-bold transition-colors hover:bg-warn/20"
        >
          {t("banner.restart_now")}
        </button>
      )}

      <ConfirmDialog
        open={confirming}
        title={t("banner.restart_confirm_title")}
        message={t("banner.restart_confirm_message")}
        busy={restart.isPending}
        onCancel={() => setConfirming(false)}
        onConfirm={async () => {
          try {
            await restart.mutateAsync();
          } catch {
            // 409/500 — fall through; the page state still tells the truth.
            setConfirming(false);
            return;
          }
          setConfirming(false);
          setRestarting(true);
          await waitForComeback();
          window.location.reload();
        }}
      />
    </div>
  );
}
