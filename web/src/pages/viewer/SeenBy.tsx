import { useState } from "react";
import { Eye } from "lucide-react";
import { api, errorMessage, type Viewers } from "../../api";
import { Avatar } from "../../components/Avatar";
import { Menu } from "../../components/Menu";
import { Tip } from "../../components/Tooltip";
import { relativeTime } from "../../lib/format";

const seenLabel = (n: number) => (n === 0 ? "No one has opened it yet" : n === 1 ? "Seen by 1 person" : `Seen by ${n} people`);

// SeenBy shows owners and editors who opened the artifact.
export function SeenBy({ id, count }: { id: string; count: number }) {
  const [data, setData] = useState<Viewers | null>(null);
  const [err, setErr] = useState("");
  const n = data?.count ?? count;
  const load = () => {
    setErr("");
    api
      .viewers(id)
      .then(setData)
      .catch((e) => setErr(errorMessage(e)));
  };

  return (
    <Menu
      align="end"
      width={296}
      className="seen-pop"
      trigger={(p) => (
        <Tip label={seenLabel(n)}>
          <button
            {...p}
            className="btn btn-ghost btn-sm vtool seen-chip"
            data-active={p["aria-expanded"]}
            aria-label={seenLabel(n)}
            onClick={(e) => {
              if (!p["aria-expanded"]) load();
              p.onClick(e);
            }}
          >
            <Eye />
            <span>{n}</span>
          </button>
        </Tip>
      )}
    >
      <div className="seen-head">{seenLabel(n)}</div>
      {err && <p className="seen-note">{err}</p>}
      {!data && !err && (
        <div className="seen-list">
          {[0, 1].map((i) => (
            <div key={i} className="skeleton" style={{ height: 26, margin: "6px 8px" }} />
          ))}
        </div>
      )}
      {data && data.viewers.length === 0 && <p className="seen-note">Share it, and the people who open it show up here.</p>}
      {data && data.viewers.length > 0 && (
        <ul className="seen-list">
          {data.viewers.map((v) => (
            <li key={v.user.id} className="seen-row">
              <Avatar user={v.user} size={26} />
              <span className="truncate">{v.user.name || v.user.email}</span>
              <time dateTime={v.viewed_at} title={new Date(v.viewed_at).toLocaleString()}>
                {relativeTime(v.viewed_at)}
              </time>
            </li>
          ))}
        </ul>
      )}
      <p className="seen-foot">Signed-in people only, the owner excluded.</p>
    </Menu>
  );
}
