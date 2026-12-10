import { useState } from "react";
import { ArrowDownUp, Check, LayoutGrid, List, Search, X } from "lucide-react";
import type { ListSort } from "../api";
import type { ViewMode } from "./ArtifactGrid";
import { Segmented } from "./Controls";
import { Menu, MenuItem } from "./Menu";

const SORTS: { v: ListSort; label: string }[] = [
  { v: "updated", label: "Last updated" },
  { v: "created", label: "Date created" },
  { v: "title", label: "Title" },
];

export function useViewMode(): [ViewMode, (m: ViewMode) => void] {
  const [m, setM] = useState<ViewMode>(() => (localStorage.getItem("vitrine.view") as ViewMode) || "grid");
  return [
    m,
    (v) => {
      localStorage.setItem("vitrine.view", v);
      setM(v);
    },
  ];
}

export function ListToolbar({
  q,
  onQ,
  sort,
  onSort,
  mode,
  onMode,
  placeholder = "Filter…",
}: {
  q: string;
  onQ: (q: string) => void;
  sort: ListSort;
  onSort: (s: ListSort) => void;
  mode: ViewMode;
  onMode: (m: ViewMode) => void;
  placeholder?: string;
}) {
  return (
    <div className="toolbar">
      <div className="input-with-icon toolbar-search">
        <Search />
        <input className="input" placeholder={placeholder} value={q} onChange={(e) => onQ(e.target.value)} aria-label="Filter artifacts" />
        {q && (
          <button className="toolbar-clear" onClick={() => onQ("")} aria-label="Clear filter">
            <X />
          </button>
        )}
      </div>
      <Menu
        align="end"
        trigger={(p) => (
          <button {...p} className="btn btn-ghost btn-sm">
            <ArrowDownUp />
            {SORTS.find((s) => s.v === sort)?.label}
          </button>
        )}
      >
        {SORTS.map((s) => (
          <MenuItem key={s.v} icon={s.v === sort ? <Check /> : <span style={{ width: 15 }} />} onSelect={() => onSort(s.v)}>
            {s.label}
          </MenuItem>
        ))}
      </Menu>
      <Segmented
        iconOnly
        label="View"
        value={mode}
        onChange={onMode}
        options={[
          { value: "grid", label: "Grid", icon: <LayoutGrid />, title: "Grid" },
          { value: "list", label: "List", icon: <List />, title: "List" },
        ]}
      />
    </div>
  );
}
