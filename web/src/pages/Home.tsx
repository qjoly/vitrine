import { useState } from "react";
import { Link, Navigate } from "react-router";
import { ArrowRight, Bot, MessageSquare, Plug, Plus, Share2 } from "lucide-react";
import type { ListSort } from "../api";
import { ArtifactGrid } from "../components/ArtifactGrid";
import { ListToolbar, useViewMode } from "../components/ListToolbar";
import { useUser } from "../lib/auth";
import { firstName, greeting } from "../lib/format";
import { useDebounced } from "../lib/hooks";
import { useArtifactList } from "../lib/useArtifactList";

export default function Home() {
  const user = useUser();
  if (user.role === "guest") return <Navigate to="/shared" replace />;
  return <MemberHome />;
}

function MemberHome() {
  const user = useUser();
  const [q, setQ] = useState("");
  const [sort, setSort] = useState<ListSort>("updated");
  const [mode, setMode] = useViewMode();
  const dq = useDebounced(q, 220);
  const recent = useArtifactList({ filter: "recent", limit: 4 });
  const mine = useArtifactList({ filter: "mine", q: dq, sort });
  const today = new Date().toLocaleDateString("en", { weekday: "long", month: "long", day: "numeric" });
  const isEmpty = mine.loaded && !mine.loading && mine.items.length === 0 && !dq;

  return (
    <div className="page">
      <header className="hero">
        <div>
          <p className="eyebrow">{today}</p>
          <h1 className="display hero-title">
            {greeting()}
            {firstName(user.name) ? `, ${firstName(user.name)}` : ""}
          </h1>
          <p className="hero-sub">Pages, dashboards and tools built by your team and their AI assistants.</p>
        </div>
        <div className="row hero-actions">
          <Link to="/settings/connect" className="btn btn-secondary">
            <Plug /> Connect AI
          </Link>
          <Link to="/new" className="btn btn-primary">
            <Plus /> New artifact
          </Link>
        </div>
      </header>

      {isEmpty ? (
        <Onboarding />
      ) : (
        <>
          {recent.items.length > 0 && (
            <section className="section">
              <div className="section-head">
                <h2>Jump back in</h2>
              </div>
              <ArtifactGrid compact items={recent.items} loading={false} mode="grid" onChange={recent.update} onRemove={(id) => (recent.remove(id), mine.remove(id))} />
            </section>
          )}

          <section className="section">
            <div className="section-head">
              <h2>
                Your artifacts
                {mine.loaded && <span className="section-count">{mine.items.length}{mine.hasMore ? "+" : ""}</span>}
              </h2>
              <ListToolbar q={q} onQ={setQ} sort={sort} onSort={setSort} mode={mode} onMode={setMode} placeholder="Filter your artifacts…" />
            </div>
            {mine.loaded && !mine.loading && mine.items.length === 0 ? (
              <div className="empty-inline">No artifact matches “{dq}”.</div>
            ) : (
              <ArtifactGrid items={mine.items} loading={mine.loading} mode={mode} onChange={mine.update} onRemove={mine.remove} hasMore={mine.hasMore} onMore={mine.more} />
            )}
          </section>
        </>
      )}
    </div>
  );
}

function Onboarding() {
  return (
    <section className="onboard">
      <div className="onboard-steps">
        <div className="onboard-step">
          <span className="onboard-num">1</span>
          <div className="onboard-icon">
            <Plug />
          </div>
          <h3>Connect your assistant</h3>
          <p>Add Vitrine to Claude, Cursor or any MCP client. Sign-in happens through your company account.</p>
          <Link to="/settings/connect" className="btn btn-dark btn-sm">
            Connect AI <ArrowRight />
          </Link>
        </div>
        <div className="onboard-step">
          <span className="onboard-num">2</span>
          <div className="onboard-icon">
            <Bot />
          </div>
          <h3>Ask for a page</h3>
          <p className="onboard-prompt">“Build a dashboard of our Q4 hiring plan and publish it to Vitrine.”</p>
          <p>Your assistant designs it, publishes it, and keeps iterating on new versions.</p>
        </div>
        <div className="onboard-step">
          <span className="onboard-num">3</span>
          <div className="onboard-icon">
            <Share2 />
          </div>
          <h3>Share and discuss</h3>
          <p>Share with people or groups, collect comments pinned to the page, and let the AI address them.</p>
          <span className="onboard-badges">
            <span className="badge">
              <MessageSquare /> Comments
            </span>
            <span className="badge">
              <Share2 /> Sharing
            </span>
          </span>
        </div>
      </div>
      <div className="onboard-alt">
        <span className="muted">Prefer doing it yourself?</span>
        <Link to="/new" className="btn btn-ghost btn-sm">
          Paste or upload a page <ArrowRight />
        </Link>
        <Link to="/templates" className="btn btn-ghost btn-sm">
          Start from a template <ArrowRight />
        </Link>
      </div>
    </section>
  );
}
