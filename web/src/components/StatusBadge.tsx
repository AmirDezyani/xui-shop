import { Badge, type BadgeTone } from "./ds/Badge";

// Product status → semantic tone. Labels come from the CALLER via i18n
// (never hardcoded English — the design's tone mapping is kept, its
// label table is not).
const TONES: Record<string, BadgeTone> = {
  pending: "warn",
  paid: "info",
  provisioned: "ok",
  expired: "neutral",
  failed: "bad",
  trial: "info",
  active: "ok",
  revoked: "bad",
};

export function StatusBadge({ kind, label }: { kind: string; label: string }) {
  return (
    <Badge tone={TONES[kind] ?? "neutral"} dot>
      {label}
    </Badge>
  );
}
