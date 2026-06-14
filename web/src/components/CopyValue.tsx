import { useState, type CSSProperties } from "react";
import { useT } from "../i18n";
import { Icon } from "./ds/Icon";

// Clipboard with execCommand fallback — navigator.clipboard needs a
// secure context, and plain-HTTP LAN installs are exactly where
// operators copy wallets and links from.
async function copyToClipboard(text: string): Promise<boolean> {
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

interface CopyValueProps {
  /** the technical value; also the default copy payload and tooltip */
  value: string;
  /** what to render (e.g. a middle-truncated form); defaults to value */
  display?: string;
  /** what to copy when it differs from value (e.g. show email, copy link) */
  copyText?: string;
  /** ellipsis-truncate the text to the container */
  truncate?: boolean;
  className?: string;
  style?: CSSProperties;
}

// CopyValue — a monospace technical value (address, hash, link, id)
// with a copy-to-clipboard affordance. Text is bidi-isolated LTR.
export function CopyValue({ value, display, copyText, truncate = false, className = "", style }: CopyValueProps) {
  const t = useT();
  const [done, setDone] = useState(false);

  const copy = async () => {
    if (await copyToClipboard(copyText ?? value)) {
      setDone(true);
      window.setTimeout(() => setDone(false), 1500);
    }
  };

  return (
    <span className={["xs-copyval", className].filter(Boolean).join(" ")} style={style}>
      <span
        className="xs-copyval__text"
        dir="ltr"
        title={value}
        style={truncate ? undefined : { whiteSpace: "normal", overflow: "visible" }}
      >
        {display ?? value}
      </span>
      <button
        type="button"
        className={["xs-copyval__btn", done ? "xs-copyval__btn--done" : ""].filter(Boolean).join(" ")}
        onClick={copy}
        aria-label={done ? t("common.copied") : t("common.copy")}
        title={done ? t("common.copied") : t("common.copy")}
      >
        <Icon name={done ? "check" : "copy"} size={14} />
      </button>
    </span>
  );
}
