// Plain controlled form fields. No form library: the largest form in
// the app (Settings) is ~14 flat fields.
import { useId, type ReactNode } from "react";
import { normalizeDigits } from "../lib/digits";

interface FieldProps {
  label: string;
  help?: string;
  children: (id: string) => ReactNode;
}

export function Field({ label, help, children }: FieldProps) {
  const id = useId();
  return (
    <div className="flex flex-col gap-1">
      <label htmlFor={id} className="text-sm text-ink-dim">
        {label}
      </label>
      {children(id)}
      {help && <p className="text-xs text-ink-dim/80">{help}</p>}
    </div>
  );
}

const inputCls =
  "rounded-md border border-edge bg-surface px-3 py-2 text-sm text-ink outline-none focus:border-accent disabled:opacity-50";

interface TextFieldProps {
  label: string;
  value: string;
  onChange: (v: string) => void;
  help?: string;
  placeholder?: string;
  ltr?: boolean; // URLs, tokens, addresses — force LTR + mono
  type?: string;
}

export function TextField({ label, value, onChange, help, placeholder, ltr, type = "text" }: TextFieldProps) {
  return (
    <Field label={label} help={help}>
      {(id) => (
        <input
          id={id}
          type={type}
          className={`${inputCls} ${ltr ? "font-mono" : ""}`}
          dir={ltr ? "ltr" : undefined}
          value={value}
          placeholder={placeholder}
          onChange={(e) => onChange(e.target.value)}
        />
      )}
    </Field>
  );
}

// SecretField is write-only: it never displays the stored secret, only
// a "set" placeholder. Submitting an empty value means "keep stored".
interface SecretFieldProps {
  label: string;
  value: string;
  onChange: (v: string) => void;
  isSet: boolean;
  setPlaceholder: string;
  unsetPlaceholder: string;
}

export function SecretField({ label, value, onChange, isSet, setPlaceholder, unsetPlaceholder }: SecretFieldProps) {
  return (
    <Field label={label}>
      {(id) => (
        <input
          id={id}
          type="password"
          autoComplete="new-password"
          className={`${inputCls} font-mono`}
          dir="ltr"
          value={value}
          placeholder={isSet ? setPlaceholder : unsetPlaceholder}
          onChange={(e) => onChange(e.target.value)}
        />
      )}
    </Field>
  );
}

// NumField parses through normalizeDigits and keeps a number state.
// inputMode (not type=number) so fa keyboards work and bidi stays sane.
interface NumFieldProps {
  label: string;
  value: number;
  onChange: (v: number) => void;
  help?: string;
  min?: number;
}

export function NumField({ label, value, onChange, help, min = 0 }: NumFieldProps) {
  return (
    <Field label={label} help={help}>
      {(id) => (
        <input
          id={id}
          inputMode="numeric"
          className={`${inputCls} font-mono`}
          dir="ltr"
          value={String(value)}
          onChange={(e) => {
            const n = Number(normalizeDigits(e.target.value) || "0");
            if (Number.isFinite(n) && Number.isInteger(n) && n >= min) onChange(n);
          }}
        />
      )}
    </Field>
  );
}

interface ToggleProps {
  label: string;
  checked: boolean;
  onChange: (v: boolean) => void;
}

export function Toggle({ label, checked, onChange }: ToggleProps) {
  return (
    <label className="flex cursor-pointer items-center justify-between gap-3 py-1 text-sm">
      <span>{label}</span>
      <button
        type="button"
        role="switch"
        aria-checked={checked}
        onClick={() => onChange(!checked)}
        className={`relative h-5 w-9 rounded-full transition-colors ${checked ? "bg-accent" : "bg-edge"}`}
      >
        <span
          className={`absolute top-0.5 size-4 rounded-full bg-surface transition-all ${
            checked ? "start-4.5" : "start-0.5"
          }`}
        />
      </button>
    </label>
  );
}

interface SelectFieldProps {
  label: string;
  value: string;
  onChange: (v: string) => void;
  options: { value: string; label: string }[];
  help?: string;
}

export function SelectField({ label, value, onChange, options, help }: SelectFieldProps) {
  return (
    <Field label={label} help={help}>
      {(id) => (
        <select id={id} className={inputCls} value={value} onChange={(e) => onChange(e.target.value)}>
          {options.map((o) => (
            <option key={o.value} value={o.value}>
              {o.label}
            </option>
          ))}
        </select>
      )}
    </Field>
  );
}

export function PrimaryButton({
  children,
  onClick,
  disabled,
  type = "button",
}: {
  children: ReactNode;
  onClick?: () => void;
  disabled?: boolean;
  type?: "button" | "submit";
}) {
  return (
    <button
      type={type}
      onClick={onClick}
      disabled={disabled}
      className="rounded-md bg-accent px-4 py-2 text-sm font-bold text-surface transition-opacity hover:opacity-90 disabled:opacity-40"
    >
      {children}
    </button>
  );
}

export function GhostButton({
  children,
  onClick,
  disabled,
  danger,
}: {
  children: ReactNode;
  onClick?: () => void;
  disabled?: boolean;
  danger?: boolean;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      disabled={disabled}
      className={`rounded-md border px-3 py-1.5 text-sm transition-colors disabled:opacity-40 ${
        danger
          ? "border-bad/50 text-bad hover:bg-bad/10"
          : "border-edge text-ink hover:border-accent hover:text-accent"
      }`}
    >
      {children}
    </button>
  );
}
