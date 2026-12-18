import { useEffect, useMemo, useRef, useState } from "react";
import { Users } from "lucide-react";
import { api, type UserRef } from "../api";
import { useDebounced } from "../lib/hooks";
import { Avatar } from "./Avatar";

export type Suggestion = { type: "user"; user: UserRef } | { type: "group"; name: string };

// PrincipalPicker searches people and groups to add, with a role to give them.
export function PrincipalPicker<R extends string>({
  roles,
  role,
  onRole,
  taken,
  exclude,
  onAdd,
  placeholder = "Add people by name or email, or a group…",
}: {
  roles: { value: R; label: string }[];
  role: R;
  onRole: (r: R) => void;
  taken: Set<string>; // "user:<email or id>" and "group:<name>", lowercase
  exclude?: string[]; // user ids never suggested
  onAdd: (s: Suggestion) => Promise<boolean>;
  placeholder?: string;
}) {
  const [q, setQ] = useState("");
  const [groups, setGroups] = useState<string[]>([]);
  const [users, setUsers] = useState<UserRef[]>([]);
  const [focus, setFocus] = useState(0);
  const dq = useDebounced(q, 180);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    api.groups().then(setGroups).catch(() => setGroups([]));
  }, []);

  useEffect(() => {
    if (!dq.trim()) return setUsers([]);
    let alive = true;
    api
      .searchUsers(dq.trim())
      .then((u) => alive && setUsers(u))
      .catch(() => alive && setUsers([]));
    return () => {
      alive = false;
    };
  }, [dq]);

  const suggestions: Suggestion[] = useMemo(() => {
    if (!q.trim()) return [];
    const ql = q.trim().toLowerCase();
    const u: Suggestion[] = users
      .filter((x) => !exclude?.includes(x.id) && !taken.has(`user:${x.email.toLowerCase()}`) && !taken.has(`user:${x.id.toLowerCase()}`))
      .slice(0, 6)
      .map((user) => ({ type: "user", user }));
    const g: Suggestion[] = groups
      .filter((n) => n.toLowerCase().includes(ql) && !taken.has(`group:${n.toLowerCase()}`))
      .slice(0, 4)
      .map((name) => ({ type: "group", name }));
    return [...u, ...g];
  }, [q, users, groups, taken, exclude]);

  useEffect(() => setFocus(0), [suggestions.length]);

  const add = async (s: Suggestion) => {
    if (await onAdd(s)) {
      setQ("");
      inputRef.current?.focus();
    }
  };

  return (
    <div className="share-add">
      <div className="share-input">
        <Users />
        <input
          ref={inputRef}
          className="input"
          placeholder={placeholder}
          value={q}
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown") {
              e.preventDefault();
              setFocus((f) => Math.min(f + 1, suggestions.length - 1));
            } else if (e.key === "ArrowUp") {
              e.preventDefault();
              setFocus((f) => Math.max(f - 1, 0));
            } else if (e.key === "Enter" && suggestions[focus]) {
              e.preventDefault();
              add(suggestions[focus]);
            }
          }}
        />
        <select className="select share-role" value={role} onChange={(e) => onRole(e.target.value as R)} aria-label="Role">
          {roles.map((r) => (
            <option key={r.value} value={r.value}>
              {r.label}
            </option>
          ))}
        </select>
        {suggestions.length > 0 && (
          <div className="share-suggest" role="listbox">
            {suggestions.map((s, i) => (
              <button
                key={s.type === "user" ? s.user.id : `g:${s.name}`}
                className="share-suggest-item"
                data-focus={i === focus}
                onMouseEnter={() => setFocus(i)}
                onClick={() => add(s)}
                role="option"
                aria-selected={i === focus}
              >
                {s.type === "user" ? (
                  <>
                    <Avatar user={s.user} size={24} />
                    <span className="share-who">
                      <span>{s.user.name || s.user.email}</span>
                      <span className="faint">{s.user.email}</span>
                    </span>
                  </>
                ) : (
                  <>
                    <span className="group-avatar">
                      <Users />
                    </span>
                    <span className="share-who">
                      <span>{s.name}</span>
                      <span className="faint">Group</span>
                    </span>
                  </>
                )}
              </button>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
