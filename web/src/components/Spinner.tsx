export function Spinner({ className = "", large = false }: { className?: string; large?: boolean }) {
  return (
    <span
      className={["kit-spinner", large ? "kit-spinner--lg" : "", className].filter(Boolean).join(" ")}
      aria-label="loading"
    />
  );
}
