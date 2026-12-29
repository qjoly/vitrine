import { api } from "../api";

type Entry = { url: string; exp: number };
const cache = new Map<string, Entry>();
const inflight = new Map<string, Promise<string>>();

// Content URLs are capability tokens; reuse them until shortly before expiry.
// draft asks for unsaved live edits on top of the latest version (editors only).
// preview is for card thumbnails, which do not count as a view.
export function viewUrl(id: string, version?: number, draft = false, preview = false): Promise<string> {
  const key = `${id}@${version ?? "latest"}${draft ? "+draft" : ""}${preview ? "+preview" : ""}`;
  const hit = cache.get(key);
  if (hit && hit.exp - Date.now() > 60_000) return Promise.resolve(hit.url);
  const pending = inflight.get(key);
  if (pending) return pending;
  const p = api
    .viewToken(id, preview ? { preview } : version ? { version } : draft ? { draft } : {})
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
