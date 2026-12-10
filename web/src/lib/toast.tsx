import { createContext, useCallback, useContext, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { CircleCheck, CircleExclamationPoint, Info, X } from "lucide-react";

type Kind = "info" | "success" | "error";
type ToastItem = { id: number; kind: Kind; message: ReactNode; action?: { label: string; onClick: () => void }; duration: number };
type Opts = { action?: { label: string; onClick: () => void }; duration?: number };
type Ctx = {
  show: (message: ReactNode, kind?: Kind, opts?: Opts) => void;
  success: (message: ReactNode, opts?: Opts) => void;
  error: (message: ReactNode, opts?: Opts) => void;
};

const ToastContext = createContext<Ctx | null>(null);

export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([]);
  const seq = useRef(0);

  const dismiss = useCallback((id: number) => setItems((l) => l.filter((t) => t.id !== id)), []);

  const show = useCallback(
    (message: ReactNode, kind: Kind = "info", opts: Opts = {}) => {
      const id = ++seq.current;
      const duration = opts.duration ?? (kind === "error" ? 6000 : 3800);
      setItems((l) => [...l.slice(-3), { id, kind, message, action: opts.action, duration }]);
      if (duration > 0) setTimeout(() => dismiss(id), duration);
    },
    [dismiss],
  );

  const ctx: Ctx = {
    show,
    success: (m, o) => show(m, "success", o),
    error: (m, o) => show(m, "error", o),
  };

  return (
    <ToastContext.Provider value={ctx}>
      {children}
      {createPortal(
        <div className="toasts" role="status" aria-live="polite">
          {items.map((t) => (
            <div key={t.id} className={`toast ${t.kind}`}>
              {t.kind === "success" ? <CircleCheck /> : t.kind === "error" ? <CircleExclamationPoint /> : <Info />}
              <span>{t.message}</span>
              {t.action && (
                <button
                  className="toast-action"
                  onClick={() => {
                    t.action!.onClick();
                    dismiss(t.id);
                  }}
                >
                  {t.action.label}
                </button>
              )}
              <button className="toast-close" aria-label="Dismiss" onClick={() => dismiss(t.id)}>
                <X size={14} />
              </button>
            </div>
          ))}
        </div>,
        document.body,
      )}
    </ToastContext.Provider>
  );
}

export function useToast(): Ctx {
  const c = useContext(ToastContext);
  if (!c) throw new Error("useToast outside ToastProvider");
  return c;
}
