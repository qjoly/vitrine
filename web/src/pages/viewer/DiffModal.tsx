import { useEffect, useMemo, useState } from "react";
import { diffLines } from "diff";
import { FileText } from "lucide-react";
import { api, type FileEntry } from "../../api";
import { Modal } from "../../components/Modal";

type FileDiff = { path: string; status: "added" | "removed" | "modified" | "same" | "binary"; parts: { added?: boolean; removed?: boolean; value: string }[]; plus: number; minus: number };

const isText = (f?: FileEntry) =>
  !!f && (f.content_type.startsWith("text/") || /json|javascript|xml|svg|typescript|markdown/.test(f.content_type) || /\.(html?|css|m?js|jsx|tsx?|md|json|svg|txt|csv)$/i.test(f.path)) && f.size < 800_000;

export function DiffModal({ artifactId, from, to, onClose }: { artifactId: string; from: number | null; to: number; onClose: () => void }) {
  const [diffs, setDiffs] = useState<FileDiff[] | null>(null);
  const [sel, setSel] = useState<string | null>(null);

  useEffect(() => {
    let alive = true;
    (async () => {
      const [a, b] = await Promise.all([from ? api.version(artifactId, from) : Promise.resolve(null), api.version(artifactId, to)]);
      const before = new Map((a?.files ?? []).map((f) => [f.path, f]));
      const after = new Map(b.files.map((f) => [f.path, f]));
      const paths = Array.from(new Set([...before.keys(), ...after.keys()])).sort();
      const out = await Promise.all(
        paths.map(async (p): Promise<FileDiff> => {
          const fa = before.get(p);
          const fb = after.get(p);
          if (!isText(fa ?? fb)) {
            const status = !fa ? "added" : !fb ? "removed" : fa.size !== fb.size ? "binary" : "same";
            return { path: p, status, parts: [], plus: 0, minus: 0 };
          }
          const [ta, tb] = await Promise.all([fa && from ? api.fileText(artifactId, from, p) : "", fb ? api.fileText(artifactId, to, p) : ""]);
          const parts = diffLines(String(ta), String(tb));
          let plus = 0;
          let minus = 0;
          for (const x of parts) {
            const n = x.count ?? x.value.split("\n").length - 1;
            if (x.added) plus += n;
            if (x.removed) minus += n;
          }
          const status = !fa ? "added" : !fb ? "removed" : plus || minus ? "modified" : "same";
          return { path: p, status, parts, plus, minus };
        }),
      );
      if (!alive) return;
      out.sort((x, y) => Number(x.status === "same") - Number(y.status === "same"));
      setDiffs(out);
      setSel(out.find((d) => d.status !== "same")?.path ?? out[0]?.path ?? null);
    })().catch(() => alive && setDiffs([]));
    return () => {
      alive = false;
    };
  }, [artifactId, from, to]);

  const current = diffs?.find((d) => d.path === sel);
  const changed = diffs?.filter((d) => d.status !== "same").length ?? 0;

  return (
    <Modal open onClose={onClose} size="xl" title={from ? `Changes in v${to}` : `Files in v${to}`} description={from ? `Compared with v${from} · ${changed} file${changed === 1 ? "" : "s"} changed` : "First version"}>
      <div className="diff">
        <nav className="diff-files">
          {!diffs && <div className="skeleton" style={{ height: 24, margin: 8 }} />}
          {diffs?.map((d) => (
            <button key={d.path} className="diff-file" aria-pressed={d.path === sel} onClick={() => setSel(d.path)}>
              <FileText />
              <span className="truncate">{d.path}</span>
              <span className={`diff-status ${d.status}`}>
                {d.status === "modified" ? (
                  <>
                    <span className="plus">+{d.plus}</span> <span className="minus">−{d.minus}</span>
                  </>
                ) : d.status === "same" ? (
                  ""
                ) : (
                  d.status
                )}
              </span>
            </button>
          ))}
        </nav>
        <div className="diff-view">{current ? <DiffBody d={current} /> : <div className="diff-empty">{diffs ? "No files" : <span className="spinner" />}</div>}</div>
      </div>
    </Modal>
  );
}

function DiffBody({ d }: { d: FileDiff }) {
  const rows = useMemo(() => {
    const out: { kind: "add" | "del" | "ctx" | "gap"; a?: number; b?: number; text: string }[] = [];
    let a = 1;
    let b = 1;
    for (const p of d.parts) {
      const lines = p.value.replace(/\n$/, "").split("\n");
      if (p.added) for (const l of lines) out.push({ kind: "add", b: b++, text: l });
      else if (p.removed) for (const l of lines) out.push({ kind: "del", a: a++, text: l });
      else {
        // Collapse long unchanged stretches to 3 lines of context on each side.
        if (lines.length > 8 && d.status === "modified") {
          lines.slice(0, 3).forEach((l) => out.push({ kind: "ctx", a: a++, b: b++, text: l }));
          out.push({ kind: "gap", text: `${lines.length - 6} unchanged lines` });
          a += lines.length - 6;
          b += lines.length - 6;
          lines.slice(-3).forEach((l) => out.push({ kind: "ctx", a: a++, b: b++, text: l }));
        } else for (const l of lines) out.push({ kind: "ctx", a: a++, b: b++, text: l });
      }
    }
    return out;
  }, [d]);

  if (d.status === "binary") return <div className="diff-empty">Binary file changed</div>;
  if (!d.parts.length) return <div className="diff-empty">{d.status === "same" ? "No changes" : `File ${d.status}`}</div>;
  return (
    <table className="diff-table">
      <tbody>
        {rows.map((r, i) =>
          r.kind === "gap" ? (
            <tr key={i} className="gap">
              <td colSpan={3}>⋯ {r.text}</td>
            </tr>
          ) : (
            <tr key={i} className={r.kind}>
              <td className="ln">{r.a ?? ""}</td>
              <td className="ln">{r.b ?? ""}</td>
              <td className="code">
                <span className="sign">{r.kind === "add" ? "+" : r.kind === "del" ? "−" : " "}</span>
                {r.text || " "}
              </td>
            </tr>
          ),
        )}
      </tbody>
    </table>
  );
}
