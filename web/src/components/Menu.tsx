import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { Link } from "react-router";

type Anchor = { x: number; y: number; w: number; h: number };
type PopoverProps = {
  anchor: Anchor | null;
  onClose: () => void;
  align?: "start" | "end";
  width?: number;
  children: ReactNode;
  className?: string;
};

// Positions a floating menu next to an anchor rect, flipping when it would overflow.
export function MenuPopover({ anchor, onClose, align = "start", width, children, className = "" }: PopoverProps) {
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{ left: number; top: number } | null>(null);
  const closeRef = useRef(onClose);
  closeRef.current = onClose;

  useLayoutEffect(() => {
    if (!anchor || !ref.current) return;
    const m = ref.current.getBoundingClientRect();
    const vw = window.innerWidth;
    const vh = window.innerHeight;
    let left = align === "end" ? anchor.x + anchor.w - m.width : anchor.x;
    left = Math.max(8, Math.min(left, vw - m.width - 8));
    let top = anchor.y + anchor.h + 6;
    if (top + m.height > vh - 8) top = Math.max(8, anchor.y - m.height - 6);
    setPos({ left, top });
  }, [anchor, align]);

  useEffect(() => {
    if (!anchor) return;
    const onDown = (e: PointerEvent) => {
      if (!ref.current?.contains(e.target as Node)) closeRef.current();
    };
    const onKey = (e: KeyboardEvent) => {
      const items = Array.from(ref.current?.querySelectorAll<HTMLElement>(".menu-item:not([disabled])") ?? []);
      const i = items.indexOf(document.activeElement as HTMLElement);
      if (e.key === "Escape") {
        e.stopPropagation();
        closeRef.current();
      } else if (e.key === "ArrowDown") {
        e.preventDefault();
        items[(i + 1) % items.length]?.focus();
      } else if (e.key === "ArrowUp") {
        e.preventDefault();
        items[(i - 1 + items.length) % items.length]?.focus();
      } else if (e.key === "Tab") {
        closeRef.current();
      }
    };
    const onScroll = (e: Event) => {
      if (!ref.current?.contains(e.target as Node)) closeRef.current();
    };
    document.addEventListener("pointerdown", onDown, true);
    window.addEventListener("keydown", onKey, true);
    window.addEventListener("resize", closeRef.current);
    window.addEventListener("scroll", onScroll, true);
    return () => {
      document.removeEventListener("pointerdown", onDown, true);
      window.removeEventListener("keydown", onKey, true);
      window.removeEventListener("resize", closeRef.current);
      window.removeEventListener("scroll", onScroll, true);
    };
  }, [anchor]);

  if (!anchor) return null;
  return createPortal(
    <div
      ref={ref}
      className={`menu ${className}`}
      role="menu"
      style={{ left: pos?.left ?? -9999, top: pos?.top ?? -9999, width, visibility: pos ? "visible" : "hidden" }}
      onClick={(e) => {
        if ((e.target as HTMLElement).closest("[data-close]")) closeRef.current();
      }}
    >
      {children}
    </div>,
    document.body,
  );
}

type MenuProps = {
  trigger: (p: { ref: React.Ref<HTMLButtonElement>; onClick: (e: React.MouseEvent) => void; "aria-expanded": boolean; "aria-haspopup": "menu" }) => ReactNode;
  align?: "start" | "end";
  width?: number;
  children: ReactNode | ((close: () => void) => ReactNode);
  className?: string;
};

export function Menu({ trigger, align = "start", width, children, className }: MenuProps) {
  const btn = useRef<HTMLButtonElement>(null);
  const [anchor, setAnchor] = useState<Anchor | null>(null);
  const close = useCallback(() => setAnchor(null), []);
  const toggle = (e: React.MouseEvent) => {
    e.stopPropagation();
    e.preventDefault();
    if (anchor) return close();
    const r = btn.current!.getBoundingClientRect();
    setAnchor({ x: r.left, y: r.top, w: r.width, h: r.height });
  };
  return (
    <>
      {trigger({ ref: btn, onClick: toggle, "aria-expanded": !!anchor, "aria-haspopup": "menu" })}
      <MenuPopover anchor={anchor} onClose={close} align={align} width={width} className={className}>
        {typeof children === "function" ? children(close) : children}
      </MenuPopover>
    </>
  );
}

export function MenuItem({
  icon,
  children,
  onSelect,
  danger,
  shortcut,
  disabled,
  keepOpen,
  href,
  external,
}: {
  icon?: ReactNode;
  children: ReactNode;
  onSelect?: () => void;
  danger?: boolean;
  shortcut?: string;
  disabled?: boolean;
  keepOpen?: boolean;
  href?: string;
  external?: boolean;
}) {
  const cls = `menu-item ${danger ? "danger" : ""}`;
  const close = keepOpen ? {} : { "data-close": "" };
  if (href && !external)
    return (
      <Link className={cls} role="menuitem" to={href} {...close}>
        {icon}
        <span className="truncate">{children}</span>
        {shortcut && <span className="shortcut">{shortcut}</span>}
      </Link>
    );
  if (href)
    return (
      <a className={cls} role="menuitem" href={href} target={external ? "_blank" : undefined} rel={external ? "noreferrer" : undefined} {...close}>
        {icon}
        <span className="truncate">{children}</span>
        {shortcut && <span className="shortcut">{shortcut}</span>}
      </a>
    );
  return (
    <button className={cls} role="menuitem" disabled={disabled} onClick={onSelect} {...close}>
      {icon}
      <span className="truncate">{children}</span>
      {shortcut && <span className="shortcut">{shortcut}</span>}
    </button>
  );
}

export const MenuSeparator = () => <div className="menu-sep" role="separator" />;
export const MenuLabel = ({ children }: { children: ReactNode }) => <div className="menu-label">{children}</div>;
