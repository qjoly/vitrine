import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { useNavigate } from "react-router";
import { Bell, CheckCheck, Settings } from "lucide-react";
import { api, errorMessage, type Notification } from "../api";
import { relativeTime } from "../lib/format";
import { useClickOutside } from "../lib/hooks";
import { useToast } from "../lib/toast";
import { Avatar } from "./Avatar";

const POLL_MS = 60_000;

type Ctx = { unread: number; setUnread: (n: number) => void };
const UnreadContext = createContext<Ctx>({ unread: 0, setUnread: () => {} });

// NotificationsProvider polls the unread count once for every bell on the page.
export function NotificationsProvider({ children }: { children: ReactNode }) {
  const [unread, setUnread] = useState(0);
  const refresh = useCallback(() => {
    api
      .unreadNotifications()
      .then(setUnread)
      .catch(() => {});
  }, []);
  useEffect(() => {
    refresh();
    const t = window.setInterval(() => document.visibilityState === "visible" && refresh(), POLL_MS);
    window.addEventListener("focus", refresh);
    return () => {
      window.clearInterval(t);
      window.removeEventListener("focus", refresh);
    };
  }, [refresh]);
  const ctx = useMemo(() => ({ unread, setUnread }), [unread]);
  return <UnreadContext.Provider value={ctx}>{children}</UnreadContext.Provider>;
}

// NotificationsBell shows the unread count and opens the inbox.
export function NotificationsBell() {
  const { unread, setUnread } = useContext(UnreadContext);
  const [open, setOpen] = useState(false);
  const btn = useRef<HTMLButtonElement>(null);
  const label = unread ? `Notifications, ${unread} unread` : "Notifications";
  return (
    <>
      <button ref={btn} className="btn btn-ghost btn-icon btn-sm bell" onClick={() => setOpen((o) => !o)} aria-label={label} title={label} aria-expanded={open}>
        <Bell />
        {unread > 0 && <span className="bell-badge">{unread > 9 ? "9+" : unread}</span>}
      </button>
      {open && <Inbox anchor={btn} onClose={() => setOpen(false)} onUnread={setUnread} />}
    </>
  );
}

function sentence(n: Notification) {
  const who = <b>{n.actor?.name || "Someone"}</b>;
  const what = <b>{n.artifact?.title ?? n.space?.name}</b>;
  switch (n.kind) {
    case "comment":
      return (
        <>
          {who} commented on {what}
        </>
      );
    case "reply":
      return (
        <>
          {who} replied on {what}
        </>
      );
    case "version":
      return (
        <>
          {who} published v{n.version} of {what}
        </>
      );
    case "share":
      return (
        <>
          {who} shared {what} with you
        </>
      );
    case "space":
      return (
        <>
          {who} added you to the {what} space
        </>
      );
  }
}

function Inbox({ anchor, onClose, onUnread }: { anchor: React.RefObject<HTMLButtonElement | null>; onClose: () => void; onUnread: (n: number) => void }) {
  const nav = useNavigate();
  const toast = useToast();
  const ref = useRef<HTMLDivElement>(null);
  const [items, setItems] = useState<Notification[] | null>(null);
  const [pos, setPos] = useState({ left: 0, top: 0 });
  useClickOutside([ref, anchor], onClose);

  useLayoutEffect(() => {
    const r = anchor.current?.getBoundingClientRect();
    if (r) setPos({ left: Math.max(8, Math.min(r.left, window.innerWidth - 368)), top: r.bottom + 6 });
  }, [anchor]);

  useEffect(() => {
    api
      .notifications({ limit: 30 })
      .then((r) => {
        setItems(r.notifications);
        onUnread(r.unread);
      })
      .catch((e) => {
        setItems([]);
        toast.error(errorMessage(e));
      });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  const unread = items?.filter((n) => !n.read).length ?? 0;
  const readAll = async () => {
    try {
      await api.readNotifications();
      setItems((l) => l?.map((n) => ({ ...n, read: true })) ?? l);
      onUnread(0);
    } catch (e) {
      toast.error(errorMessage(e));
    }
  };
  const openOne = (n: Notification) => {
    if (!n.read) {
      api.readNotifications([n.id]).catch(() => {});
      onUnread(Math.max(0, unread - 1));
    }
    onClose();
    if (n.space) nav(`/s/${n.space.id}`);
    else if (n.artifact) nav(`/a/${n.artifact.id}${n.kind === "comment" || n.kind === "reply" ? "?panel=comments" : ""}`);
  };

  return createPortal(
    <div className="inbox" ref={ref} role="dialog" aria-label="Notifications" style={{ left: pos.left, top: pos.top }}>
      <div className="inbox-head">
        <span>Notifications</span>
        <span className="spacer" />
        {unread > 0 && (
          <button className="btn btn-ghost btn-sm" onClick={readAll}>
            <CheckCheck /> Mark all read
          </button>
        )}
        <button
          className="btn btn-ghost btn-icon btn-sm"
          onClick={() => {
            onClose();
            nav("/settings/notifications");
          }}
          aria-label="Notification settings"
          title="Notification settings"
        >
          <Settings />
        </button>
      </div>
      <div className="inbox-list">
        {items === null && (
          <div className="stack" style={{ padding: 8 }}>
            <div className="skeleton" style={{ height: 44 }} />
            <div className="skeleton" style={{ height: 44 }} />
          </div>
        )}
        {items?.length === 0 && (
          <div className="inbox-empty">
            <Bell />
            <b>You're all caught up</b>
            <span>Comments on your artifacts, replies to your threads, news from artifacts you follow and spaces you join show up here.</span>
          </div>
        )}
        {items?.map((n) => (
          <button key={n.id} className="inbox-item" data-unread={!n.read} onClick={() => openOne(n)}>
            <Avatar user={n.actor} size={28} />
            <span className="inbox-text">
              <span className="inbox-line">{sentence(n)}</span>
              {n.excerpt && <span className="inbox-excerpt">{n.excerpt}</span>}
              <span className="inbox-time faint">{relativeTime(n.created_at)}</span>
            </span>
            {!n.read && <span className="inbox-dot" aria-label="Unread" />}
          </button>
        ))}
      </div>
    </div>,
    document.body,
  );
}
