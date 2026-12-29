import { useEffect, useRef, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { X } from "lucide-react";

type Props = {
  open: boolean;
  onClose: () => void;
  title?: ReactNode;
  description?: ReactNode;
  icon?: ReactNode;
  footer?: ReactNode;
  size?: "md" | "lg" | "xl";
  children?: ReactNode;
  className?: string;
};

export function Modal({ open, onClose, title, description, icon, footer, size = "md", children, className = "" }: Props) {
  const ref = useRef<HTMLDivElement>(null);
  const closeRef = useRef(onClose);
  closeRef.current = onClose;

  useEffect(() => {
    if (!open) return;
    const prev = document.activeElement as HTMLElement | null;
    const onKey = (e: KeyboardEvent) => {
      // A menu opened from the dialog takes Escape first.
      if (e.key === "Escape" && !document.querySelector(".menu")) {
        e.stopPropagation();
        closeRef.current();
      }
    };
    window.addEventListener("keydown", onKey, true);
    requestAnimationFrame(() => {
      const el = ref.current?.querySelector<HTMLElement>("[autofocus], input:not([type=hidden]), textarea, select, button.btn-primary");
      el?.focus();
    });
    return () => {
      window.removeEventListener("keydown", onKey, true);
      prev?.focus?.();
    };
  }, [open]);

  if (!open) return null;
  return createPortal(
    <div className="modal-backdrop" onPointerDown={(e) => e.target === e.currentTarget && onClose()}>
      <div ref={ref} className={`modal ${size === "lg" ? "modal-lg" : size === "xl" ? "modal-xl" : ""} ${className}`} role="dialog" aria-modal="true">
        {(title || description) && (
          <div className="modal-header">
            {icon && <div className="modal-icon">{icon}</div>}
            <div style={{ flex: 1, minWidth: 0 }}>
              {title && <h2>{title}</h2>}
              {description && <p>{description}</p>}
            </div>
            <button className="btn btn-ghost btn-icon btn-sm" onClick={onClose} aria-label="Close">
              <X />
            </button>
          </div>
        )}
        {children}
        {footer && <div className="modal-footer">{footer}</div>}
      </div>
    </div>,
    document.body,
  );
}
