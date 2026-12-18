import { useEffect, useRef, useState } from "react";
import type { Artifact } from "../api";
import { ArtifactCard, ArtifactRow } from "./ArtifactCard";
import { ShareDialog } from "./ShareDialog";
import { MoveToSpaceDialog } from "./SpaceDialogs";

export type ViewMode = "grid" | "list";

export function ArtifactGrid({
  items,
  loading,
  mode,
  onChange,
  onRemove,
  hasMore,
  onMore,
  trash,
  compact,
}: {
  items: Artifact[];
  loading: boolean;
  mode: ViewMode;
  onChange: (a: Artifact) => void;
  onRemove: (id: string) => void;
  hasMore?: boolean;
  onMore?: () => void;
  trash?: boolean;
  compact?: boolean;
}) {
  const [sharing, setSharing] = useState<Artifact | null>(null);
  const [moving, setMoving] = useState<Artifact | null>(null);
  const sentinel = useRef<HTMLDivElement>(null);
  const moreRef = useRef(onMore);
  moreRef.current = onMore;

  useEffect(() => {
    if (!hasMore || !sentinel.current) return;
    const io = new IntersectionObserver(([e]) => e.isIntersecting && moreRef.current?.(), { rootMargin: "400px" });
    io.observe(sentinel.current);
    return () => io.disconnect();
  }, [hasMore, items.length]);

  const handlers = { onChange, onRemove, onShare: setSharing, onMove: setMoving };

  return (
    <>
      {mode === "grid" ? (
        <div className={`agrid ${compact ? "compact" : ""}`}>
          {items.map((a) => (
            <ArtifactCard key={a.id} a={a} trash={trash} {...handlers} />
          ))}
          {loading && Array.from({ length: items.length ? 3 : compact ? 4 : 8 }).map((_, i) => <CardSkeleton key={`s${i}`} />)}
        </div>
      ) : (
        <div className="alist" role="table">
          <div className="alist-head" role="row">
            <span />
            <span>Name</span>
            <span>Owner</span>
            <span>Access</span>
            <span>Version</span>
            <span>{trash ? "Deleted" : "Updated"}</span>
            <span />
          </div>
          {items.map((a) => (
            <ArtifactRow key={a.id} a={a} trash={trash} {...handlers} />
          ))}
          {loading && Array.from({ length: 4 }).map((_, i) => <div key={i} className="skeleton" style={{ height: 44, margin: "6px 0" }} />)}
        </div>
      )}
      {hasMore && <div ref={sentinel} style={{ height: 1 }} />}
      <ShareDialog artifact={sharing} open={!!sharing} onClose={() => setSharing(null)} onChange={(a) => onChange(a)} />
      {moving && <MoveToSpaceDialog artifact={moving} onClose={() => setMoving(null)} onMoved={onChange} />}
    </>
  );
}

function CardSkeleton() {
  return (
    <div className="acard skeleton-card" aria-hidden="true">
      <div className="acard-thumb">
        <div className="skeleton" style={{ position: "absolute", inset: 0, borderRadius: 0 }} />
      </div>
      <div className="acard-body">
        <div className="skeleton" style={{ width: 22, height: 22, borderRadius: 6 }} />
        <div style={{ flex: 1, display: "grid", gap: 6 }}>
          <div className="skeleton" style={{ width: "70%", height: 12 }} />
          <div className="skeleton" style={{ width: "45%", height: 10 }} />
        </div>
      </div>
    </div>
  );
}
