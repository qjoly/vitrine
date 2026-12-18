import { useCallback, useEffect, useRef, useState } from "react";
import { api, type Artifact, type ListFilter, type ListSort } from "../api";

export function useArtifactList(p: { filter: ListFilter; q?: string; sort?: ListSort; tag?: string; space?: string; limit?: number; enabled?: boolean }) {
  const [items, setItems] = useState<Artifact[]>([]);
  const [cursor, setCursor] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<unknown>(null);
  const [loaded, setLoaded] = useState(false);
  const busy = useRef(false);
  const key = `${p.filter}|${p.q ?? ""}|${p.sort ?? ""}|${p.tag ?? ""}|${p.space ?? ""}|${p.limit ?? ""}`;
  const keyRef = useRef(key);
  keyRef.current = key;

  useEffect(() => {
    if (p.enabled === false) return;
    const ctl = new AbortController();
    setLoading(true);
    setError(null);
    api
      .list({ filter: p.filter, q: p.q, sort: p.sort, tag: p.tag, space: p.space, limit: p.limit ?? 24, signal: ctl.signal })
      .then((r) => {
        setItems(r.items ?? []);
        setCursor(r.next_cursor);
        setLoaded(true);
      })
      .catch((e) => e?.name !== "AbortError" && setError(e))
      .finally(() => !ctl.signal.aborted && setLoading(false));
    return () => ctl.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, p.enabled]);

  const more = useCallback(async () => {
    if (!cursor || busy.current) return;
    busy.current = true;
    setLoading(true);
    const k = keyRef.current;
    try {
      const r = await api.list({ filter: p.filter, q: p.q, sort: p.sort, tag: p.tag, space: p.space, limit: p.limit ?? 24, cursor });
      if (k !== keyRef.current) return;
      setItems((l) => [...l, ...r.items.filter((a) => !l.some((b) => b.id === a.id))]);
      setCursor(r.next_cursor);
    } catch (e) {
      setError(e);
    } finally {
      busy.current = false;
      setLoading(false);
    }
  }, [cursor, p.filter, p.q, p.sort, p.tag, p.space, p.limit]);

  const update = useCallback((a: Artifact) => setItems((l) => l.map((x) => (x.id === a.id ? { ...x, ...a, space: a.space } : x))), []);
  const remove = useCallback((id: string) => setItems((l) => l.filter((x) => x.id !== id)), []);

  return { items, loading, loaded, error, hasMore: !!cursor, more, update, remove };
}
