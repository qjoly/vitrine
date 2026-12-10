import { useState } from "react";
import { Link, useParams } from "react-router";
import { Compass, Hash, LayoutTemplate, Plug, Star, Trash, Users } from "lucide-react";
import type { ListFilter, ListSort } from "../api";
import { ArtifactGrid } from "../components/ArtifactGrid";
import { EmptyState } from "../components/EmptyState";
import { ListToolbar, useViewMode } from "../components/ListToolbar";
import { useDebounced } from "../lib/hooks";
import { useInstance } from "../lib/instance";
import { useArtifactList } from "../lib/useArtifactList";

type Conf = { title: string; sub: string; icon: typeof Users; empty: string; emptyBody: string };

const CONF: Partial<Record<ListFilter, Conf>> = {
  shared: {
    title: "Shared with me",
    sub: "Artifacts teammates shared with you directly or through your groups.",
    icon: Users,
    empty: "Nothing shared with you yet",
    emptyBody: "When someone shares an artifact with you or one of your groups, it shows up here.",
  },
  org: {
    title: "Explore",
    sub: "Everything published to the whole organization.",
    icon: Compass,
    empty: "No organization-wide artifacts yet",
    emptyBody: "Set an artifact’s access to “Organization” to make it discoverable by everyone here.",
  },
  favorites: {
    title: "Favorites",
    sub: "Your starred artifacts, one click away.",
    icon: Star,
    empty: "No favorites yet",
    emptyBody: "Star an artifact to pin it here.",
  },
  templates: {
    title: "Templates",
    sub: "Starting points for new artifacts. Using one gives you a copy you own.",
    icon: LayoutTemplate,
    empty: "No templates yet",
    emptyBody: "Mark any artifact as a template from its menu to offer it as a starting point.",
  },
  trash: {
    title: "Trash",
    sub: "Restore artifacts or delete them forever.",
    icon: Trash,
    empty: "Trash is empty",
    emptyBody: "Artifacts you move to the trash land here.",
  },
};

export default function ListPage({ filter }: { filter: ListFilter }) {
  const { tag } = useParams();
  const { instance } = useInstance();
  const [q, setQ] = useState("");
  const [sort, setSort] = useState<ListSort>("updated");
  const [mode, setMode] = useViewMode();
  const dq = useDebounced(q, 220);
  const list = useArtifactList({ filter, q: dq, sort, tag });

  const conf: Conf = tag
    ? { title: tag, sub: "Artifacts tagged with this label.", icon: Hash, empty: "Nothing tagged here", emptyBody: "" }
    : (CONF[filter] ?? CONF.shared!);
  const I = conf.icon;
  const sub = filter === "org" ? `Everything published to all of ${instance.name || "the organization"}.` : conf.sub;

  return (
    <div className="page">
      <header className="page-head">
        <div className="page-head-icon">
          <I />
        </div>
        <div style={{ flex: 1, minWidth: 0 }}>
          <h1>{conf.title}</h1>
          <p className="muted">{sub}</p>
        </div>
        <ListToolbar q={q} onQ={setQ} sort={sort} onSort={setSort} mode={mode} onMode={setMode} />
      </header>

      {list.loaded && !list.loading && list.items.length === 0 ? (
        dq ? (
          <div className="empty-inline">No artifact matches “{dq}”.</div>
        ) : (
          <EmptyState
            title={conf.empty}
            actions={
              filter === "shared" || filter === "org" ? (
                <Link to="/settings/connect" className="btn btn-secondary">
                  <Plug /> Connect your AI
                </Link>
              ) : undefined
            }
          >
            {conf.emptyBody}
          </EmptyState>
        )
      ) : (
        <ArtifactGrid
          items={list.items}
          loading={list.loading}
          mode={mode}
          onChange={list.update}
          onRemove={list.remove}
          hasMore={list.hasMore}
          onMore={list.more}
          trash={filter === "trash"}
        />
      )}
    </div>
  );
}
