const palette: Record<string, string> = {
  pending: "bg-warn/15 text-warn border-warn/40",
  paid: "bg-accent/15 text-accent border-accent/40",
  provisioned: "bg-ok/15 text-ok border-ok/40",
  expired: "bg-edge/40 text-ink-dim border-edge",
  failed: "bg-bad/15 text-bad border-bad/40",
  trial: "bg-warn/15 text-warn border-warn/40",
  active: "bg-ok/15 text-ok border-ok/40",
  revoked: "bg-bad/15 text-bad border-bad/40",
};

export function StatusBadge({ kind, label }: { kind: string; label: string }) {
  const cls = palette[kind] ?? "bg-edge/40 text-ink-dim border-edge";
  return (
    <span className={`inline-block rounded-full border px-2 py-0.5 text-xs whitespace-nowrap ${cls}`}>{label}</span>
  );
}
