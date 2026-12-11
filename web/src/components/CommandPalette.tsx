import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { useNavigate } from "react-router";
import { Compass, CornerDownLeft, House, KeyRound, LayoutTemplate, Moon, Plug, Plus, Search, Settings, Shield, Star, Sun, Users } from "lucide-react";
import { api, type Artifact } from "../api";
import { useAuth } from "../lib/auth";
import { relativeTime } from "../lib/format";
import { useDebounced, useHotkey } from "../lib/hooks";
import { useTheme } from "../lib/theme";
import { ArtifactIcon } from "./ArtifactBits";

type Ctx = { open: () => void };
const PaletteContext = createContext<Ctx>({ open: () => {} });
export const usePalette = () => useContext(PaletteContext);

type Item = { id: string; label: string; hint?: string; icon: ReactNode; run: () => void; group: string };

export function CommandPaletteProvider({ children }: { children: ReactNode }) {
  const [open, setOpen] = useState(false);
  useHotkey("mod+k", (e) => {
    e.preventDefault();
    setOpen((o) => !o);
  });
  const ctx = useMemo(() => ({ open: () => setOpen(true) }), []);
  return (
    <PaletteContext.Provider value={ctx}>
      {children}
      {open && <Palette onClose={() => setOpen(false)} />}
    </PaletteContext.Provider>
  );
}

function Palette({ onClose }: { onClose: () => void }) {
  const nav = useNavigate();
  const { user } = useAuth();
  const { theme, toggle } = useTheme();
  const [q, setQ] = useState("");
  const [results, setResults] = useState<Artifact[]>([]);
  const [recent, setRecent] = useState<Artifact[]>([]);
  const [loading, setLoading] = useState(false);
  const [active, setActive] = useState(0);
  const dq = useDebounced(q, 160);
  const listRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    api
      .list({ filter: "recent", limit: 5 })
      .then((p) => setRecent(p.items))
      .catch(() => {});
  }, []);

  useEffect(() => {
    if (!dq.trim()) return setResults([]);
    const ctl = new AbortController();
    setLoading(true);
    api
      .list({ filter: "all", q: dq.trim(), limit: 8, signal: ctl.signal })
      .then((p) => setResults(p.items))
      .catch(() => {})
      .finally(() => !ctl.signal.aborted && setLoading(false));
    return () => ctl.abort();
  }, [dq]);

  const go = useCallback(
    (to: string) => {
      onClose();
      nav(to);
    },
    [nav, onClose],
  );

  const items: Item[] = useMemo(() => {
    const ql = q.trim().toLowerCase();
    const artifacts = (ql ? results : recent).map<Item>((a) => ({
      id: `a:${a.id}`,
      label: a.title || "Untitled",
      hint: `${a.owner.name} · ${relativeTime(a.updated_at)}`,
      icon: <ArtifactIcon a={a} size={16} />,
      run: () => go(`/a/${a.id}`),
      group: ql ? "Artifacts" : "Recent",
    }));
    const membersOnly = new Set(["new", "home", "explore", "tpl"]);
    const actions: Item[] = [
      { id: "new", label: "New artifact", icon: <Plus />, run: () => go("/new"), group: "Actions" },
      { id: "home", label: "Go to Home", icon: <House />, run: () => go("/"), group: "Actions" },
      { id: "shared", label: "Shared with me", icon: <Users />, run: () => go("/shared"), group: "Actions" },
      { id: "explore", label: "Explore organization", icon: <Compass />, run: () => go("/explore"), group: "Actions" },
      { id: "fav", label: "Favorites", icon: <Star />, run: () => go("/favorites"), group: "Actions" },
      { id: "tpl", label: "Templates", icon: <LayoutTemplate />, run: () => go("/templates"), group: "Actions" },
      { id: "connect", label: "Connect an AI assistant", icon: <Plug />, run: () => go("/settings/connect"), group: "Actions" },
      { id: "tokens", label: "Access tokens", icon: <KeyRound />, run: () => go("/settings/tokens"), group: "Actions" },
      { id: "settings", label: "Settings", icon: <Settings />, run: () => go("/settings"), group: "Actions" },
      {
        id: "theme",
        label: theme === "dark" ? "Switch to light theme" : "Switch to dark theme",
        icon: theme === "dark" ? <Sun /> : <Moon />,
        run: () => {
          toggle();
          onClose();
        },
        group: "Actions",
      },
      ...(user?.role === "admin" ? [{ id: "admin", label: "Administration", icon: <Shield />, run: () => go("/admin"), group: "Actions" }] : []),
    ]
      .filter((i) => !(user?.role === "guest" && membersOnly.has(i.id)))
      .filter((i) => !ql || i.label.toLowerCase().includes(ql));
    return [...artifacts, ...actions];
  }, [q, results, recent, theme, toggle, go, onClose, user]);

  useEffect(() => setActive(0), [items.length, dq]);

  useEffect(() => {
    listRef.current?.querySelector<HTMLElement>(`[data-index="${active}"]`)?.scrollIntoView({ block: "nearest" });
  }, [active]);

  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setActive((a) => Math.min(a + 1, items.length - 1));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setActive((a) => Math.max(a - 1, 0));
    } else if (e.key === "Enter") {
      e.preventDefault();
      items[active]?.run();
    } else if (e.key === "Escape") {
      e.preventDefault();
      onClose();
    }
  };

  let lastGroup = "";
  return createPortal(
    <div className="modal-backdrop palette-backdrop" onPointerDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className="palette" role="dialog" aria-label="Command palette">
        <div className="palette-input">
          <Search />
          <input autoFocus placeholder="Search artifacts or type a command…" value={q} onChange={(e) => setQ(e.target.value)} onKeyDown={onKey} />
          {loading && <span className="spinner" />}
          <span className="kbd">esc</span>
        </div>
        <div className="palette-list" ref={listRef} role="listbox">
          {items.length === 0 && !loading && <div className="palette-empty">No results for “{q}”</div>}
          {items.map((it, i) => {
            const header = it.group !== lastGroup ? it.group : null;
            lastGroup = it.group;
            return (
              <div key={it.id}>
                {header && <div className="palette-group">{header}</div>}
                <button
                  className="palette-item"
                  data-index={i}
                  data-active={i === active}
                  onMouseMove={() => setActive(i)}
                  onClick={it.run}
                  role="option"
                  aria-selected={i === active}
                >
                  <span className="palette-icon">{it.icon}</span>
                  <span className="truncate">{it.label}</span>
                  {it.hint && <span className="palette-hint truncate">{it.hint}</span>}
                  {i === active && <CornerDownLeft className="palette-enter" />}
                </button>
              </div>
            );
          })}
        </div>
      </div>
    </div>,
    document.body,
  );
}
