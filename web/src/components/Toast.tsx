import { createContext, useCallback, useContext, useRef, useState, type ReactNode } from "react";

interface ToastItem {
  id: number;
  kind: "ok" | "error";
  text: string;
}

const ToastContext = createContext<(kind: ToastItem["kind"], text: string) => void>(() => {});

export function useToast() {
  return useContext(ToastContext);
}

export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([]);
  const nextID = useRef(1);

  const push = useCallback((kind: ToastItem["kind"], text: string) => {
    const id = nextID.current++;
    setItems((prev) => [...prev, { id, kind, text }]);
    window.setTimeout(() => setItems((prev) => prev.filter((t) => t.id !== id)), 4000);
  }, []);

  return (
    <ToastContext.Provider value={push}>
      {children}
      <div className="fixed bottom-4 start-1/2 z-50 flex w-full max-w-md -translate-x-1/2 flex-col gap-2 px-4 ltr:-translate-x-1/2 rtl:translate-x-1/2">
        {items.map((t) => (
          <div
            key={t.id}
            className={`rounded-lg border px-4 py-2 text-sm shadow-lg ${
              t.kind === "ok"
                ? "border-ok/40 bg-panel text-ok"
                : "border-bad/40 bg-panel text-bad"
            }`}
          >
            {t.text}
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  );
}
