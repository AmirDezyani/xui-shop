export interface TabDef {
  id: string;
  label: string;
  count?: number;
}

interface TabsProps {
  tabs: TabDef[];
  value: string;
  onChange: (id: string) => void;
  className?: string;
}

// Tabs — underline tab bar, controlled via value/onChange.
export function Tabs({ tabs, value, onChange, className = "" }: TabsProps) {
  return (
    <div className={["xs-tabs", className].filter(Boolean).join(" ")} role="tablist">
      {tabs.map((t) => (
        <button
          key={t.id}
          type="button"
          role="tab"
          aria-selected={value === t.id}
          className={["xs-tab", value === t.id ? "xs-tab--active" : ""].filter(Boolean).join(" ")}
          onClick={() => onChange(t.id)}
        >
          {t.label}
          {t.count != null ? <span className="xs-tab__count">{t.count}</span> : null}
        </button>
      ))}
    </div>
  );
}
