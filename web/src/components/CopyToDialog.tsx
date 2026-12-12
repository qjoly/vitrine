import { useEffect, useState } from "react";
import { Copy, Search } from "lucide-react";
import { api, errorMessage, type Artifact } from "../api";
import { relativeTime } from "../lib/format";
import { useDebounced } from "../lib/hooks";
import { useToast } from "../lib/toast";
import { ArtifactIcon } from "./ArtifactBits";
import { Modal } from "./Modal";

// CopyToDialog picks an artifact the user can edit and hands it to onPick.
export function CopyToDialog({
  open,
  onClose,
  sourceId,
  what,
  onPick,
}: {
  open: boolean;
  onClose: () => void;
  sourceId: string;
  what: string;
  onPick: (dest: Artifact) => Promise<void>;
}) {
  const toast = useToast();
  const [q, setQ] = useState("");
  const [items, setItems] = useState<Artifact[] | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const dq = useDebounced(q, 160);

  useEffect(() => {
    if (!open) return;
    const ctl = new AbortController();
    api
      .list({ filter: dq.trim() ? "all" : "recent", q: dq.trim(), limit: 40, signal: ctl.signal })
      .then((p) => setItems(p.items.filter((a) => a.id !== sourceId && a.role !== "viewer" && !a.deleted_at && !a.is_template)))
      .catch(() => !ctl.signal.aborted && setItems([]));
    return () => ctl.abort();
  }, [open, dq, sourceId]);

  const pick = async (a: Artifact) => {
    setBusy(a.id);
    try {
      await onPick(a);
      onClose();
    } catch (e) {
      toast.error(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  return (
    <Modal open={open} onClose={onClose} icon={<Copy />} title={`Copy ${what}`} description="Pick an artifact you can edit.">
      <div className="copyto">
        <label className="palette-input copyto-search">
          <Search />
          <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search artifacts" aria-label="Search artifacts" />
        </label>
        <div className="palette-list" role="listbox">
          {items === null && <div className="palette-empty">Loading…</div>}
          {items?.length === 0 && <div className="palette-empty">{q ? `No artifact you can edit matches “${q}”` : "Search for an artifact you can edit"}</div>}
          {items?.map((a) => (
            <button key={a.id} className="palette-item" onClick={() => pick(a)} disabled={busy !== null}>
              <span className="palette-icon">
                <ArtifactIcon a={a} size={16} />
              </span>
              <span className="truncate">{a.title}</span>
              <span className="palette-hint truncate">{busy === a.id ? "Copying…" : relativeTime(a.updated_at)}</span>
            </button>
          ))}
        </div>
      </div>
    </Modal>
  );
}
