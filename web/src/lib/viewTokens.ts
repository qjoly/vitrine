import { api } from "../api";

type Entry = { url: string; exp: number };
const cache = new Map<string, Entry>();
const inflight = new Map<string, Promise<string>>();

// Content URLs are capability tokens; reuse them until shortly before expiry.
export function viewUrl(id: string, version?: number): Promise<string> {
  const key = `${id}@${version ?? "latest"}`;
  const hit = cache.get(key);
  if (hit && hit.exp - Date.now() > 60_000) return Promise.resolve(hit.url);
  const pending = inflight.get(key);
  if (pending) return pending;
  const p = api
    .viewToken(id, version ? { version } : {})
    .then((r) => {
      cache.set(key, { url: r.url, exp: new Date(r.expires_at).getTime() || Date.now() + 600_000 });
      return r.url;
    })
    .finally(() => inflight.delete(key));
  inflight.set(key, p);
  return p;
}

export function invalidateViewUrl(id: string) {
  for (const k of cache.keys()) if (k.startsWith(`${id}@`)) cache.delete(k);
}

export const SANDBOX = "allow-scripts allow-forms allow-popups allow-popups-to-escape-sandbox allow-modals allow-downloads";
