import { useEffect, useRef, useState } from "react";
import type { Artifact } from "../api";
import { gradientFor, gradientForDark } from "../lib/hash";
import { useTheme } from "../lib/theme";
import { SANDBOX, viewUrl } from "../lib/viewTokens";
import { ArtifactIcon } from "./ArtifactBits";

const VW = 1280;
const VH = 800;

// Lazily renders a live, scaled-down, non-interactive preview of an artifact.
export function Thumbnail({ a, live = true }: { a: Artifact; live?: boolean }) {
  const box = useRef<HTMLDivElement>(null);
  const [visible, setVisible] = useState(false);
  const [url, setUrl] = useState<string | null>(null);
  const [loaded, setLoaded] = useState(false);
  const [scale, setScale] = useState(0.25);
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
    const ro = new ResizeObserver(([e]) => setScale(e.contentRect.width / VW));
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
    viewUrl(a.id)
      .then((u) => alive && setUrl(u))
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [visible, a.id, a.version?.id]);

  const bg = theme === "dark" ? gradientForDark(a.id) : gradientFor(a.id);

  return (
    <div ref={box} className="thumb" style={{ background: bg }}>
      <div className={`thumb-placeholder ${loaded ? "hidden" : ""}`}>
        <span className="thumb-glyph">
          <ArtifactIcon a={a} size={30} />
        </span>
      </div>
      {url && (
        <iframe
          src={url}
          title=""
          aria-hidden="true"
          tabIndex={-1}
          loading="lazy"
          sandbox={SANDBOX}
          className={loaded ? "ready" : ""}
          style={{ width: VW, height: VH, transform: `scale(${scale})` }}
          onLoad={() => setTimeout(() => setLoaded(true), 350)}
        />
      )}
    </div>
  );
}
