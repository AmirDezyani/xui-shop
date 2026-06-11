// Homegrown i18n — flat dot-key tables, {var} interpolation, runtime
// fa/en switch with RTL/LTR flip. Deliberately not i18next: ~8 pages
// of strings need none of its machinery, and TS gives us compile-time
// key safety for free via JSON inference.
import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from "react";
import en from "./locales/en.json";
import faJson from "./locales/fa.json";

export type MsgKey = keyof typeof en;
export type Lang = "fa" | "en";

// COMPILE ERROR here = fa.json is missing a key that en.json has.
const fa: Record<MsgKey, string> = faJson;

const tables: Record<Lang, Record<MsgKey, string>> = { en, fa };

function applyLangToDocument(lang: Lang) {
  document.documentElement.lang = lang;
  document.documentElement.dir = lang === "fa" ? "rtl" : "ltr";
}

export function initialLang(): Lang {
  try {
    return localStorage.getItem("lang") === "en" ? "en" : "fa";
  } catch {
    return "fa";
  }
}

export type Translate = (key: MsgKey, vars?: Record<string, string | number>) => string;

interface I18nValue {
  lang: Lang;
  t: Translate;
  setLang: (l: Lang) => void;
}

const I18nContext = createContext<I18nValue | null>(null);

export function I18nProvider({ children }: { children: ReactNode }) {
  const [lang, setLangState] = useState<Lang>(initialLang);

  const setLang = useCallback((l: Lang) => {
    setLangState(l);
    try {
      localStorage.setItem("lang", l);
    } catch {
      // private mode etc. — language just won't persist
    }
    applyLangToDocument(l);
  }, []);

  const t = useCallback<Translate>(
    (key, vars) => {
      let msg = tables[lang][key] ?? en[key] ?? key;
      if (vars) {
        for (const [k, v] of Object.entries(vars)) {
          msg = msg.replaceAll(`{${k}}`, String(v));
        }
      }
      return msg;
    },
    [lang],
  );

  const value = useMemo(() => ({ lang, t, setLang }), [lang, t, setLang]);
  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n(): I18nValue {
  const v = useContext(I18nContext);
  if (!v) throw new Error("useI18n outside I18nProvider");
  return v;
}

export function useT(): Translate {
  return useI18n().t;
}
