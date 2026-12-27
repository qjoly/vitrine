import { useEffect, useState } from "react";
import { useNavigate, useParams } from "react-router";
import { Boxes, Ellipsis, LogOut, Pencil, Trash, Users, Webhook } from "lucide-react";
import { api, errorMessage, type ListSort, type Space } from "../api";
import { ArtifactGrid } from "../components/ArtifactGrid";
import { confirm } from "../components/Confirm";
import { EmptyState } from "../components/EmptyState";
import { ListToolbar, useViewMode } from "../components/ListToolbar";
import { Menu, MenuItem, MenuSeparator } from "../components/Menu";
import { SpaceFormDialog, SpaceMembersDialog, SpaceWebhookDialog } from "../components/SpaceDialogs";
import { useUser } from "../lib/auth";
import { useDebounced } from "../lib/hooks";
import { useSpaces } from "../lib/spaces";
import { useToast } from "../lib/toast";
import { useArtifactList } from "../lib/useArtifactList";
import NotFound from "./NotFound";

const ROLE_LABEL = { viewer: "Viewer", editor: "Editor", manager: "Manager" } as const;

export default function SpacePage() {
  const { id = "" } = useParams();
  const me = useUser();
  const nav = useNavigate();
  const toast = useToast();
  const { reload } = useSpaces();
  const [space, setSpace] = useState<Space | null>(null);
  const [missing, setMissing] = useState(false);
  const [dialog, setDialog] = useState<"edit" | "members" | "webhook" | null>(null);
  const [q, setQ] = useState("");
  const [sort, setSort] = useState<ListSort>("updated");
  const [mode, setMode] = useViewMode();
  const dq = useDebounced(q, 220);
  const list = useArtifactList({ filter: "all", q: dq, sort, space: id, enabled: !!space });

  useEffect(() => {
    setSpace(null);
    setMissing(false);
    api
      .space(id)
      .then(setSpace)
      .catch(() => setMissing(true));
  }, [id]);

  if (missing) return <NotFound />;
  if (!space) return <div className="page" />;

  const changed = (s: Space) => {
    setSpace(s);
    reload();
  };

  const remove = async () => {
    const ok = await confirm({
      title: `Delete “${space.name}”?`,
      message: "Its artifacts stay with their owners, outside any space. Members lose the access the space gave them.",
      confirmLabel: "Delete space",
      danger: true,
    });
    if (!ok) return;
    try {
      await api.deleteSpace(space.id);
      reload();
      nav("/");
    } catch (e) {
      toast.error(errorMessage(e));
    }
  };

  const leave = async () => {
    if (!(await confirm({ title: `Leave “${space.name}”?`, message: "You lose the access this space gave you.", confirmLabel: "Leave" }))) return;
    try {
      await api.removeSpaceMember(space.id, "user", me.id);
      reload();
      nav("/");
    } catch (e) {
      toast.error(errorMessage(e));
    }
  };

  const memberCount = space.members?.length ?? 0;

  return (
    <div className="page">
      <header className="page-head">
        <div className="page-head-icon space-head-icon">{space.icon || <Boxes />}</div>
        <div style={{ flex: 1, minWidth: 0 }}>
          <h1 className="truncate">{space.name}</h1>
          <p className="muted">
            {space.description || "A shared space"} · {space.role ? ROLE_LABEL[space.role] : "Admin"}
          </p>
        </div>
        <button className="btn btn-secondary btn-sm" onClick={() => setDialog("members")}>
          <Users /> {memberCount} {memberCount === 1 ? "member" : "members"}
        </button>
        {(space.can_manage || space.role) && (
          <Menu
            align="end"
            width={200}
            trigger={(p) => (
              <button {...p} className="btn btn-ghost btn-icon btn-sm" aria-label="Space actions">
                <Ellipsis />
              </button>
            )}
          >
            {space.can_manage && (
              <MenuItem icon={<Pencil />} onSelect={() => setDialog("edit")}>
                Edit space…
              </MenuItem>
            )}
            {space.can_manage && (
              <MenuItem icon={<Webhook />} onSelect={() => setDialog("webhook")}>
                Webhook…
              </MenuItem>
            )}
            {space.role && (
              <MenuItem icon={<LogOut />} onSelect={leave}>
                Leave space
              </MenuItem>
            )}
            {space.can_manage && (
              <>
                <MenuSeparator />
                <MenuItem icon={<Trash />} danger onSelect={remove}>
                  Delete space
                </MenuItem>
              </>
            )}
          </Menu>
        )}
      </header>
      <div className="row" style={{ justifyContent: "flex-end", marginBottom: 16 }}>
        <ListToolbar q={q} onQ={setQ} sort={sort} onSort={setSort} mode={mode} onMode={setMode} />
      </div>

      {list.loaded && !list.loading && list.items.length === 0 ? (
        dq ? (
          <div className="empty-inline">No artifact matches “{dq}”.</div>
        ) : (
          <EmptyState title="Nothing in this space yet">
            Owners move their artifacts here from the artifact’s menu (Move to space…), or an assistant publishes them with the space’s id.
          </EmptyState>
        )
      ) : (
        <ArtifactGrid
          items={list.items}
          loading={list.loading}
          mode={mode}
          onChange={(a) => (a.space?.id === space.id ? list.update(a) : list.remove(a.id))}
          onRemove={list.remove}
          hasMore={list.hasMore}
          onMore={list.more}
        />
      )}

      {dialog === "edit" && (
        <SpaceFormDialog
          space={space}
          onClose={() => setDialog(null)}
          onSaved={(s) => {
            changed(s);
            setDialog(null);
          }}
        />
      )}
      {dialog === "webhook" && <SpaceWebhookDialog space={space} onClose={() => setDialog(null)} />}
      {dialog === "members" && <SpaceMembersDialog space={space} onClose={() => setDialog(null)} onChange={changed} />}
    </div>
  );
}
