import { useEffect, useState, useSyncExternalStore } from "react";
import { collab, getSyncedVersion, receiveUpdates, sendableUpdates } from "@codemirror/collab";
import { ChangeSet, StateEffect, StateField, type Extension } from "@codemirror/state";
import { Decoration, EditorView, ViewPlugin, WidgetType, type DecorationSet, type ViewUpdate } from "@codemirror/view";
import { ApiError, api, type LiveBatch } from "../api";

export type LivePeer = {
  id: string;
  user: { id?: string; name: string; avatar_url?: string };
  state?: { path?: string; anchor?: number; head?: number };
};

const COLORS = ["#e5484d", "#0091ff", "#30a46c", "#f76b15", "#8e4ec6", "#d6409f", "#12a594", "#c99a00"];

export function peerColor(id: string): string {
  let h = 0;
  for (const c of id) h = (h * 31 + c.charCodeAt(0)) | 0;
  return COLORS[Math.abs(h) % COLORS.length];
}

type Listener = (type: string, data: Record<string, unknown>) => void;

// LiveHub is one editor's connection to an artifact's co-editing session.
export class LiveHub {
  key = "";
  you = "";
  peers: Record<string, LivePeer> = {};
  connected = false;
  private es: EventSource;
  private files = new Map<string, (b: LiveBatch | null) => void>();
  private subs = new Set<() => void>();
  private listeners = new Set<Listener>();

  constructor(readonly id: string) {
    this.es = new EventSource(`/api/artifacts/${encodeURIComponent(id)}/live`);
    this.es.addEventListener("presence", (ev) => {
      const d = parse(ev) as { type: string; key?: string; you?: string; peers?: LivePeer[]; peer?: LivePeer; id?: string };
      if (d.type === "hello") {
        this.key = d.key ?? "";
        this.you = d.you ?? "";
        this.peers = Object.fromEntries((d.peers ?? []).map((p) => [p.id, p]));
        this.connected = true;
        // Events may have been missed while disconnected.
        for (const fn of this.files.values()) fn(null);
      } else if (d.type === "peer" && d.peer) this.peers = { ...this.peers, [d.peer.id]: d.peer };
      else if (d.type === "leave" && d.id) {
        const { [d.id]: _, ...rest } = this.peers;
        this.peers = rest;
      }
      this.notify();
    });
    this.es.addEventListener("updates", (ev) => {
      const b = parse(ev) as LiveBatch;
      this.files.get(b.path)?.(b);
      this.emit("updates", b);
    });
    for (const t of ["saved", "file", "gone", "error"]) this.es.addEventListener(t, (ev) => this.emit(t, parse(ev)));
    this.es.onerror = () => {
      this.connected = false;
      this.notify();
    };
  }

  // watch receives a file's updates, or null when the editor should pull what it missed.
  watch(path: string, fn: (b: LiveBatch | null) => void) {
    this.files.set(path, fn);
    return () => {
      if (this.files.get(path) === fn) this.files.delete(path);
    };
  }

  on(fn: Listener) {
    this.listeners.add(fn);
    return () => void this.listeners.delete(fn);
  }

  subscribe = (fn: () => void) => {
    this.subs.add(fn);
    return () => void this.subs.delete(fn);
  };

  close() {
    this.es.close();
  }

  private emit(type: string, data: Record<string, unknown>) {
    for (const fn of this.listeners) fn(type, data);
  }

  private notify() {
    for (const fn of this.subs) fn();
  }
}

function parse(ev: Event): Record<string, unknown> {
  try {
    return JSON.parse((ev as MessageEvent).data);
  } catch {
    return {};
  }
}

// useLiveHub joins an artifact's co-editing session while id is set.
export function useLiveHub(id: string | null): LiveHub | null {
  const [hub, setHub] = useState<LiveHub | null>(null);
  useEffect(() => {
    if (!id) return setHub(null);
    const h = new LiveHub(id);
    setHub(h);
    return () => h.close();
  }, [id]);
  return hub;
}

const none = () => () => {};

// useLivePeers re-renders on presence changes and returns the other editors.
export function useLivePeers(hub: LiveHub | null): LivePeer[] {
  const snap = useSyncExternalStore(hub?.subscribe ?? none, () => hub?.peers);
  return Object.values(snap ?? {}).filter((p) => p.id !== hub?.you);
}

type Cursor = { id: string; name: string; color: string; anchor: number; head: number };

const setCursors = StateEffect.define<Cursor[]>();

class Caret extends WidgetType {
  constructor(
    readonly name: string,
    readonly color: string,
  ) {
    super();
  }
  eq(o: Caret) {
    return o.name === this.name && o.color === this.color;
  }
  toDOM() {
    const el = document.createElement("span");
    el.className = "cm-peer-caret";
    el.style.borderColor = this.color;
    const label = el.appendChild(document.createElement("span"));
    label.textContent = this.name;
    label.style.background = this.color;
    return el;
  }
}

const cursorField = StateField.define<Cursor[]>({
  create: () => [],
  update(cs, tr) {
    for (const e of tr.effects) if (e.is(setCursors)) cs = e.value;
    const max = tr.startState.doc.length;
    if (tr.docChanged) cs = cs.map((c) => ({ ...c, anchor: tr.changes.mapPos(Math.min(c.anchor, max)), head: tr.changes.mapPos(Math.min(c.head, max)) }));
    const len = tr.state.doc.length;
    return cs.map((c) => ({ ...c, anchor: Math.min(c.anchor, len), head: Math.min(c.head, len) }));
  },
  provide: (f) =>
    EditorView.decorations.from(f, (cs): DecorationSet =>
      Decoration.set(
        cs.flatMap((c) => {
          const out = [Decoration.widget({ widget: new Caret(c.name, c.color), side: 1 }).range(c.head)];
          if (c.anchor !== c.head)
            out.push(Decoration.mark({ attributes: { style: `background: ${c.color}33` } }).range(Math.min(c.anchor, c.head), Math.max(c.anchor, c.head)));
          return out;
        }),
        true,
      ),
    ),
});

const cursorTheme = EditorView.baseTheme({
  ".cm-peer-caret": { position: "relative", borderLeft: "2px solid", marginLeft: "-1px", marginRight: "-1px" },
  ".cm-peer-caret > span": {
    position: "absolute",
    bottom: "100%",
    left: "-2px",
    fontSize: "10px",
    lineHeight: "1.4",
    padding: "0 4px",
    borderRadius: "3px 3px 3px 0",
    color: "#fff",
    whiteSpace: "nowrap",
    pointerEvents: "none",
    fontFamily: "var(--font-sans, sans-serif)",
  },
});

type SyncOptions = {
  hub: LiveHub;
  path: string;
  startVersion: number;
  onReset: () => void;
  onError: (e: unknown) => void;
};

// liveSync keeps an editor in step with the server: it pushes local changes, applies others', and shows their cursors.
export function liveSync({ hub, path, startVersion, onReset, onError }: SyncOptions): Extension {
  const plugin = ViewPlugin.fromClass(
    class {
      pushing = false;
      awaiting = 0;
      done = false;
      echo = 0;
      cursorAt = 0;
      cursorTimer = 0;
      off: (() => void)[];

      constructor(readonly view: EditorView) {
        this.off = [hub.watch(path, (b) => (b ? this.receive(b) : void this.pull())), hub.subscribe(() => this.showPeers())];
        queueMicrotask(() => this.showPeers());
      }

      update(u: ViewUpdate) {
        if (u.docChanged) this.push();
        if (u.selectionSet && u.view.hasFocus) this.sendCursor();
      }

      receive(b: LiveBatch) {
        if (this.done) return;
        const synced = getSyncedVersion(this.view.state);
        if (b.from > synced) return void this.pull();
        const fresh = b.updates.slice(synced - b.from);
        if (!fresh.length) return;
        this.view.dispatch(receiveUpdates(this.view.state, fresh.map((u) => ({ changes: ChangeSet.fromJSON(u.changes), clientID: u.clientID }))));
        this.push();
      }

      async pull() {
        if (this.done) return;
        try {
          this.receive(await api.livePull(hub.id, path, getSyncedVersion(this.view.state)));
        } catch (e) {
          if (e instanceof ApiError && e.status === 409) onReset();
          else onError(e);
        }
      }

      async push() {
        const ups = sendableUpdates(this.view.state);
        const version = getSyncedVersion(this.view.state);
        // Wait for the echo of what was sent before sending more.
        if (this.done || this.pushing || !ups.length || version < this.awaiting) return;
        this.pushing = true;
        try {
          const r = await api.livePush(hub.id, { path, version, updates: ups.map((u) => ({ clientID: u.clientID, changes: u.changes.toJSON() })) });
          this.awaiting = r.version;
          clearTimeout(this.echo);
          this.echo = window.setTimeout(() => getSyncedVersion(this.view.state) < this.awaiting && this.pull(), 3000);
        } catch (e) {
          if (e instanceof ApiError && e.status === 409) {
            if (e.code === "behind") await this.pull();
            else onReset();
          } else onError(e);
        } finally {
          this.pushing = false;
        }
        if (!this.done && sendableUpdates(this.view.state).length) setTimeout(() => this.push(), 50);
      }

      sendCursor() {
        clearTimeout(this.cursorTimer);
        const wait = Math.max(0, this.cursorAt + 150 - Date.now());
        this.cursorTimer = window.setTimeout(() => {
          if (this.done || !hub.key) return;
          this.cursorAt = Date.now();
          const { anchor, head } = this.view.state.selection.main;
          api.liveCursor(hub.id, { key: hub.key, path, anchor, head }).catch(() => {});
        }, wait);
      }

      showPeers() {
        if (this.done) return;
        const cursors = Object.values(hub.peers)
          .filter((p) => p.id !== hub.you && p.state?.path === path)
          .map((p) => ({ id: p.id, name: p.user.name, color: peerColor(p.id), anchor: p.state?.anchor ?? 0, head: p.state?.head ?? 0 }));
        this.view.dispatch({ effects: setCursors.of(cursors) });
      }

      destroy() {
        this.done = true;
        this.off.forEach((f) => f());
        clearTimeout(this.echo);
        clearTimeout(this.cursorTimer);
      }
    },
  );
  return [collab({ startVersion }), cursorField, cursorTheme, plugin];
}
