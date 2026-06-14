interface SwitchProps {
  checked: boolean;
  /** app convention: value-typed onChange */
  onChange: (v: boolean) => void;
  label?: string;
  disabled?: boolean;
  id?: string;
}

// Switch — a labelled on/off toggle for boolean settings.
export function Switch({ checked, onChange, label, disabled = false, id }: SwitchProps) {
  return (
    <label className={["xs-switch", disabled ? "xs-switch--disabled" : ""].filter(Boolean).join(" ")}>
      <input
        type="checkbox"
        role="switch"
        checked={checked}
        onChange={(e) => onChange(e.target.checked)}
        disabled={disabled}
        id={id}
      />
      <span className="xs-switch__track">
        <span className="xs-switch__thumb" />
      </span>
      {label ? <span className="xs-switch__label">{label}</span> : null}
    </label>
  );
}
