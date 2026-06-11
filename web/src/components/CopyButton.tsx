import { useState } from "react";
import { useT } from "../i18n";
import { CheckIcon, CopyIcon } from "./icons";

// Clipboard with execCommand fallback — navigator.clipboard needs a
// secure context, and plain-HTTP LAN installs are exactly where
// operators copy wallets from.
async function copyText(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // fall through
  }
  try {
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.style.position = "fixed";
    ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.select();
    const ok = document.execCommand("copy");
    document.body.removeChild(ta);
    return ok;
  } catch {
    return false;
  }
}

export function CopyButton({ text }: { text: string }) {
  const t = useT();
  const [copied, setCopied] = useState(false);
  return (
    <button
      type="button"
      title={copied ? t("common.copied") : t("common.copy")}
      onClick={async () => {
        if (await copyText(text)) {
          setCopied(true);
          window.setTimeout(() => setCopied(false), 1500);
        }
      }}
      className={`align-middle ${copied ? "text-ok" : "text-ink-dim hover:text-accent"}`}
    >
      {copied ? <CheckIcon /> : <CopyIcon />}
    </button>
  );
}
