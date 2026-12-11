import { useRef } from "react";
import { X } from "lucide-react";
import { Avatar } from "../../components/Avatar";
import { Tip } from "../../components/Tooltip";
import { useClickOutside } from "../../lib/hooks";

export type Viewer = { id: string; name: string; avatar_url?: string; guest?: boolean };
export type PresencePeer = { id: string; user: Viewer };

// othersFrom lists each other person once, whatever their number of open tabs.
export function othersFrom(peers: Record<string, PresencePeer>, me?: string): Viewer[] {
  const seen = new Map<string, Viewer>();
  for (const p of Object.values(peers)) {
    const u = p.user;
    if (u?.id && u.id !== me && !seen.has(u.id)) seen.set(u.id, u);
  }
  return [...seen.values()];
}

export const peopleLabel = (n: number) => (n === 1 ? "1 other person here" : `${n} other people here`);

export function Facepile({ people, open, onToggle }: { people: Viewer[]; open: boolean; onToggle: () => void }) {
  const label = peopleLabel(people.length);
  return (
    <Tip label={people.map((p) => p.name).join(", ")}>
      <button className="facepile avatar-stack" data-active={open} data-people onClick={onToggle} aria-label={label} aria-expanded={open}>
        {people.slice(0, 3).map((u) => (
          <Avatar key={u.id} user={u} size={24} title="" />
        ))}
        {people.length > 3 && <span className="facepile-more">+{people.length - 3}</span>}
      </button>
    </Tip>
  );
}

// low: opened from the page's own header, so it must not cover it.
export function PeoplePopover({ people, low, onClose }: { people: Viewer[]; low?: boolean; onClose: () => void }) {
  const ref = useRef<HTMLDivElement>(null);
  // The facepile toggles it itself.
  const facepile = useRef<HTMLElement | null>(document.querySelector("[data-people]"));
  useClickOutside([ref, facepile], onClose);
  return (
    <div className={`people-pop ${low ? "low" : ""}`} ref={ref} role="dialog" aria-label="People here">
      <div className="people-pop-head">
        <span>{people.length ? peopleLabel(people.length) : "Nobody else is here"}</span>
        <button className="btn btn-ghost btn-icon btn-sm" onClick={onClose} aria-label="Close">
          <X />
        </button>
      </div>
      {people.map((u) => (
        <div key={u.id} className="people-row">
          <Avatar user={u} size={26} />
          <span className="truncate">{u.name}</span>
          {u.guest && <span className="badge">Guest</span>}
        </div>
      ))}
    </div>
  );
}
