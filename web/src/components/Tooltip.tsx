import { useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";

type Props = { label: ReactNode; shortcut?: string; side?: "top" | "bottom"; children: ReactNode; disabled?: boolean };

export function Tip({ label, shortcut, side = "bottom", children, disabled }: Props) {
  const ref = useRef<HTMLSpanElement>(null);
  const timer = useRef<number | undefined>(undefined);
  const [pos, setPos] = useState<{ x: number; y: number } | null>(null);

  const show = () => {
    if (disabled) return;
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => {
      const r = ref.current?.getBoundingClientRect();
      if (r) setPos({ x: r.left + r.width / 2, y: side === "bottom" ? r.bottom + 6 : r.top - 6 });
    }, 380);
  };
  const hide = () => {
    window.clearTimeout(timer.current);
    setPos(null);
  };

  return (
    <span ref={ref} className="tip-wrap" onMouseEnter={show} onMouseLeave={hide} onPointerDown={hide} onFocus={show} onBlur={hide}>
      {children}
      {pos &&
        createPortal(
          <div
            className="tooltip"
            role="tooltip"
            style={{
              left: pos.x,
              top: pos.y,
              transform: `translate(-50%, ${side === "bottom" ? "0" : "-100%"})`,
            }}
          >
            {label}
            {shortcut && <span className="kbd">{shortcut}</span>}
          </div>,
          document.body,
        )}
    </span>
  );
}
