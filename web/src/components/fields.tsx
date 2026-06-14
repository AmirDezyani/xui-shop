// Form fields — app-typed wrappers (string onChange, Persian digit
// normalization, write-only secrets) rendering the design system's
// xs-field / xs-input / xs-select classes. No form library: the
// largest form in the app (Settings) is ~14 flat fields.
import { useId, type ReactNode } from "react";
import { normalizeDigits } from "../lib/digits";
import { Switch } from "./ds/Switch";

interface FieldProps {
  label: string;
  help?: string;
  error?: string;
  children: (id: string) => ReactNode;
}

export function Field({ label, help, error, children }: FieldProps) {
  const id = useId();
  return (
    <div className="xs-field">
      <label htmlFor={id} className="xs-field__label">
        {label}
      </label>
      {children(id)}
      {error ? <span className="xs-field__error">{error}</span> : help ? <span className="xs-field__hint">{help}</span> : null}
    </div>
  );
}

interface TextFieldProps {
  label: string;
  value: string;
  onChange: (v: string) => void;
  help?: string;
  placeholder?: string;
  /** URLs, tokens, addresses — force LTR + mono */
  ltr?: boolean;
  type?: string;
}

export function TextField({ label, value, onChange, help, placeholder, ltr, type = "text" }: TextFieldProps) {
  return (
    <Field label={label} help={help}>
      {(id) => (
        <input
          id={id}
          type={type}
          className={["xs-input", ltr ? "xs-input--mono" : ""].filter(Boolean).join(" ")}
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
          className="xs-input xs-input--mono"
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
          className="xs-input xs-input--mono"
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

// Toggle — kept as the app-facing name; renders the DS Switch.
export function Toggle({ label, checked, onChange }: ToggleProps) {
  return <Switch checked={checked} onChange={onChange} label={label} />;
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
        <select id={id} className="xs-select" value={value} onChange={(e) => onChange(e.target.value)}>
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
