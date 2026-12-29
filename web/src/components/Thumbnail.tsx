import { useEffect, useRef, useState } from "react";
import { api, type Artifact } from "../api";
import { pagesOf, parseCanvas } from "../lib/canvas";
import { gradientFor, gradientForDark } from "../lib/hash";
import { useTheme } from "../lib/theme";
import { SANDBOX, viewUrl } from "../lib/viewTokens";
import { ArtifactIcon } from "./ArtifactBits";

const VW = 1280;
const VH = 800;

// Lazily renders a live, scaled-down, non-interactive preview of an artifact. A canvas shows its
// cover: the first page of its first tab, at that page's width.
export function Thumbnail({ a, live = true }: { a: Artifact; live?: boolean }) {
  const box = useRef<HTMLDivElement>(null);
  const [visible, setVisible] = useState(false);
  const [url, setUrl] = useState<string | null>(null);
  const [loaded, setLoaded] = useState(false);
  const [width, setWidth] = useState(VW / 4);
  const [cover, setCover] = useState<{ file: string; w: number } | null>(null);
  const { theme } = useTheme();

  useEffect(() => {
    const el = box.current;
    if (!el || !live) return;
    const io = new IntersectionObserver(
      ([e]) => {
        if (e.isIntersecting) {
          setVisible(true);
          io.disconnect();
        }
      },
      { rootMargin: "200px" },
    );
    io.observe(el);
    const ro = new ResizeObserver(([e]) => setWidth(e.contentRect.width));
    ro.observe(el);
    return () => {
      io.disconnect();
      ro.disconnect();
    };
  }, [live]);

  useEffect(() => {
    if (!visible) return;
    let alive = true;
    setLoaded(false);
    const canvas = a.kind === "canvas" && a.version?.entry;
    Promise.all([
      viewUrl(a.id, undefined, false, true),
      canvas ? api.fileBytes(a.id, a.version.number, canvas).then((b) => pagesOf(parseCanvas(JSON.parse(new TextDecoder().decode(b))))[0] ?? null) : null,
    ])
      .then(([u, page]) => {
        if (!alive) return;
        setCover(page ? { file: page.file!, w: page.w } : null);
        setUrl(u);
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [visible, a.id, a.version?.id]);

  const bg = theme === "dark" ? gradientForDark(a.id) : gradientFor(a.id);
  const vw = cover?.w ?? VW;
  const scale = width / vw;

  return (
    <div ref={box} className="thumb" style={{ background: bg }}>
      <div className={`thumb-placeholder ${loaded ? "hidden" : ""}`}>
        <span className="thumb-glyph">
          <ArtifactIcon a={a} size={30} />
        </span>
      </div>
      {url && (
        <iframe
          src={cover ? url + cover.file.split("/").map(encodeURIComponent).join("/") : url}
          title=""
          aria-hidden="true"
          tabIndex={-1}
          loading="lazy"
          sandbox={SANDBOX}
          className={loaded ? "ready" : ""}
          style={{ width: vw, height: (vw * VH) / VW, transform: `scale(${scale})` }}
          onLoad={() => setTimeout(() => setLoaded(true), 350)}
        />
      )}
    </div>
  );
}
