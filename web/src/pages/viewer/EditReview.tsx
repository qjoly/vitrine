import { useEffect, useRef, useState } from "react";
import { ArrowUpDown, Check, CopyPlus, Trash2, Type } from "lucide-react";
import type { VisualOp } from "../../api";

// One line of the review list. Entries are written here from the ops about to be sent and the pinned version's
// source, never from words the frame supplied: a page script can post ops of its own.
type Entry =
  | { op: VisualOp; kind: "text"; before: string; after: string }
  | { op: VisualOp; kind: "move"; block: string; ref: string; where: "before" | "after" | "up" | "down" }
  | { op: VisualOp; kind: "delete" | "duplicate"; block: string };

const MAX = 64;
const decoder = new TextDecoder("utf-8", { ignoreBOM: true });
const SKIP = new Set(["script", "style", "template", "noscript"]);
const BLOCK = /^(address|article|aside|blockquote|br|dd|details|div|dl|dt|figcaption|figure|footer|form|h[1-6]|header|hr|li|main|nav|ol|p|pre|section|summary|table|td|th|tr|ul)$/;

const collapse = (s: string) => s.replace(/\s+/g, " ").trim();

function clip(s: string, max = MAX): string {
  const cs = Array.from(s);
  if (cs.length <= max) return s;
  let t = cs.slice(0, max - 1).join("");
  const sp = t.lastIndexOf(" ");
  if (sp > t.length - 14) t = t.slice(0, sp);
  return t.replace(/[\s·,;:]+$/, "") + "…";
}

// Visible text of an HTML slice, parsed inert (DOMParser runs no script and loads nothing), blocks apart with " · ".
function htmlText(src: string, blocks: boolean): string {
  const doc = new DOMParser().parseFromString(src.slice(0, 200_000), "text/html");
  const parts = [""];
  const walk = (n: Node) => {
    for (let c = n.firstChild; c; c = c.nextSibling) {
      if (c.nodeType === Node.TEXT_NODE) parts[parts.length - 1] += (c as Text).data;
      else if (c.nodeType === Node.ELEMENT_NODE && !SKIP.has((c as Element).localName)) {
        const block = blocks && BLOCK.test((c as Element).localName);
        if (block) parts.push("");
        walk(c);
        if (block) parts.push("");
      }
    }
  };
  walk(doc.documentElement);
  return parts.map(collapse).filter(Boolean).join(" · ");
}

const tagOf = (src: string) => {
  const m = /^\s*<([a-zA-Z][^\s/>]*)/.exec(src);
  return m ? `<${m[1].toLowerCase()}>` : "";
};
const lines = (s: string) => s.split("\n").map(collapse).filter(Boolean);

// Old and new text cut around their first difference, so a change late in a long text still shows.
function around(a: string, b: string): [string, string] {
  let p = 0;
  while (p < a.length && p < b.length && a[p] === b[p]) p++;
  let from = 0;
  if (p > MAX - 16) {
    from = p - 24;
    const sp = a.lastIndexOf(" ", from + 8);
    if (sp > from - 16) from = sp + 1;
  }
  const cut = (s: string) => (from ? "…" + clip(s.slice(from), MAX - 1) : clip(s));
  return [cut(a), cut(b)];
}

function describeOps(ops: VisualOp[], bytes: Map<string, Uint8Array>): Entry[] {
  const md = (f: string) => /\.md$/i.test(f);
  const source = (f: string, s: number, e: number) => {
    const b = bytes.get(f);
    if (!b || e > b.length) throw new Error(`${f} has no range ${s}-${e}`);
    return decoder.decode(b.subarray(s, e));
  };
  // A block's text as the earlier ops of this list left it.
  const latest = new Map<string, string>();
  const key = (f: string, s: number, e: number) => `${f}:${s}-${e}`;
  const current = (f: string, s: number, e: number) => latest.get(key(f, s, e)) ?? source(f, s, e);
  const label = (f: string, s: number, e: number, fallback: boolean, max = MAX) => {
    const src = current(f, s, e);
    if (md(f)) return clip(lines(src)[0] ?? "", max);
    const t = latest.has(key(f, s, e)) ? src : htmlText(src, true);
    return clip(t, max) || (fallback ? tagOf(src) : "");
  };

  return ops.map((op): Entry => {
    const { file: f, start: s, end: e } = op;
    switch (op.op) {
      case "text": {
        const k = key(f, s, e);
        if (md(f)) {
          const next = op.markdown ?? "";
          const was = lines(current(f, s, e));
          const now = lines(next);
          let i = 0;
          while (i < was.length && i < now.length && was[i] === now[i]) i++;
          latest.set(k, next);
          const [before, after] = around(was[i] ?? "", now[i] ?? "");
          return { op, kind: "text", before, after };
        }
        const was = latest.get(k) ?? htmlText(source(f, s, e), false);
        const now = collapse((op.text ?? []).join(""));
        latest.set(k, now);
        const [before, after] = around(was, now);
        return { op, kind: "text", before, after };
      }
      case "move": {
        const r = op.ref!;
        const ref = label(f, r.start, r.end, false, 40);
        const where = ref ? op.place! : r.start < s ? "up" : "down";
        return { op, kind: "move", block: label(f, s, e, true, 40), ref, where };
      }
      default:
        return { op, kind: op.op, block: label(f, s, e, true) };
    }
  });
}

const KIND = {
  text: { icon: Type, name: "Text edited" },
  move: { icon: ArrowUpDown, name: "Moved" },
  delete: { icon: Trash2, name: "Deleted" },
  duplicate: { icon: CopyPlus, name: "Duplicated" },
};

const Snip = ({ text, gone }: { text: string; gone?: boolean }) =>
  text ? <q className={gone ? "review-gone" : undefined}>{text}</q> : <span className="review-empty">empty</span>;

function Line({ e }: { e: Entry }) {
  switch (e.kind) {
    case "text":
      return (
        <>
          <Snip text={e.before} gone /> <span className="review-arrow" aria-hidden="true">→</span> <Snip text={e.after} />
        </>
      );
    case "move":
      return (
        <>
          <Snip text={e.block} /> moved {e.where}
          {e.ref && (
            <>
              {" "}
              <Snip text={e.ref} />
            </>
          )}
        </>
      );
    case "delete":
      return <Snip text={e.block} gone />;
    default:
      return <Snip text={e.block} />;
  }
}

type Props = {
  ops: VisualOp[];
  load: (files: string[]) => Promise<Map<string, Uint8Array>>;
  saving: boolean;
  stale: boolean;
  onSave: (ops: VisualOp[]) => void;
  onBack: () => void;
  onHighlight: (op: VisualOp) => void;
};

// The review step of visual editing: every pending change, saved only from here.
export function EditReview({ ops, load, saving, stale, onSave, onBack, onHighlight }: Props) {
  const box = useRef<HTMLElement>(null);
  const saveBtn = useRef<HTMLButtonElement>(null);
  // The list on screen and the ops it was built from: Save sends exactly these.
  const [built, setBuilt] = useState<{ ops: VisualOp[]; entries: Entry[] } | null>(null);
  const [failed, setFailed] = useState(false);
  // A list that changes while open blocks Save for a moment, so a last-instant change is seen first.
  const [settling, setSettling] = useState(false);
  const shown = useRef(false);
  const settleTimer = useRef(0);

  useEffect(() => {
    const prev = document.activeElement as HTMLElement | null;
    box.current?.focus();
    return () => {
      clearTimeout(settleTimer.current);
      if (prev?.isConnected) prev.focus();
    };
  }, []);

  useEffect(() => {
    let off = false;
    setFailed(false);
    load([...new Set(ops.map((o) => o.file))])
      .then((bytes) => describeOps(ops, bytes))
      .then(
        (entries) => {
          if (off) return;
          setBuilt({ ops, entries });
          if (shown.current) {
            setSettling(true);
            clearTimeout(settleTimer.current);
            settleTimer.current = window.setTimeout(() => setSettling(false), 800);
          }
          shown.current = true;
        },
        () => !off && setFailed(true),
      );
    return () => {
      off = true;
    };
  }, [ops, load]);

  const n = built?.entries.length ?? ops.length;
  const canSave = !!built && built.ops === ops && built.ops.length > 0 && !settling && !saving && !stale && !failed;
  const save = () => {
    if (canSave) onSave(built.ops);
  };

  return (
    <aside
      ref={box}
      className="vpanel review"
      role="dialog"
      aria-labelledby="review-title"
      aria-describedby="review-help"
      tabIndex={-1}
      onKeyDown={(e) => {
        if (e.key === "Escape") {
          e.preventDefault();
          e.stopPropagation();
          onBack();
        } else if (e.key === "Enter" && !e.nativeEvent.isComposing) {
          // Enter on another button (a change, Back) does that button's job.
          const t = e.target as HTMLElement;
          if (t !== saveBtn.current && t.closest("button")) return;
          e.preventDefault();
          save();
        }
      }}
    >
      <header className="review-head">
        <h2 id="review-title">
          Review {n} {n === 1 ? "change" : "changes"}
        </h2>
        <p id="review-help" className="review-help">
          {stale ? "A newer version was published: these changes can’t be saved." : "Saved together as a new version. Click one to see it on the page."}
        </p>
      </header>
      {failed ? (
        <p className="review-note">Couldn’t list these changes: they can’t be saved.</p>
      ) : !built ? (
        <div className="review-note">
          <span className="spinner" />
        </div>
      ) : !built.entries.length ? (
        <p className="review-note">No changes left to save.</p>
      ) : (
        <ol className="review-list" aria-busy={built.ops !== ops}>
          {built.entries.map((e, i) => {
            const K = KIND[e.kind];
            return (
              <li key={i}>
                <button type="button" className="review-item" onClick={() => onHighlight(e.op)}>
                  <span className={`review-kind ${e.kind}`} role="img" aria-label={K.name} title={K.name}>
                    <K.icon aria-hidden="true" />
                  </span>
                  <span className="review-line">
                    <Line e={e} />
                  </span>
                </button>
              </li>
            );
          })}
        </ol>
      )}
      <footer className="review-foot">
        <button type="button" className="btn btn-secondary btn-sm" onClick={onBack}>
          Back to editing <span className="kbd">esc</span>
        </button>
        <button ref={saveBtn} type="button" className="btn btn-primary btn-sm" onClick={save} disabled={!canSave}>
          {saving ? <span className="spinner" /> : <Check />} Save as new version <span className="kbd">↵</span>
        </button>
      </footer>
    </aside>
  );
}
