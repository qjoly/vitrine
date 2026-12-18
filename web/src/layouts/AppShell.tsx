import { useEffect, useState } from "react";
import { NavLink, Outlet, useLocation, useNavigate } from "react-router";
import { Boxes, ChevronsUpDown, Compass, Hash, House, LayoutTemplate, LogOut, Menu as MenuIcon, Monitor, Moon, Plug, Plus, Search, Settings, Shield, Star, Sun, Trash, Users } from "lucide-react";
import { api } from "../api";
import { Avatar } from "../components/Avatar";
import { CommandPaletteProvider, usePalette } from "../components/CommandPalette";
import { Logo } from "../components/Logo";
import { Menu, MenuItem, MenuLabel, MenuSeparator } from "../components/Menu";
import { NotificationsBell, NotificationsProvider } from "../components/Notifications";
import { SpaceFormDialog } from "../components/SpaceDialogs";
import { useAuth, useUser } from "../lib/auth";
import { modKey } from "../lib/hooks";
import { useInstance } from "../lib/instance";
import { SpacesProvider, useSpaces } from "../lib/spaces";
import { useTheme, type ThemeMode } from "../lib/theme";

export function AppShell() {
  return (
    <CommandPaletteProvider>
      <NotificationsProvider>
        <SpacesProvider>
          <Shell />
        </SpacesProvider>
      </NotificationsProvider>
    </CommandPaletteProvider>
  );
}

function Shell() {
  const [drawer, setDrawer] = useState(false);
  const loc = useLocation();
  useEffect(() => setDrawer(false), [loc.pathname]);

  return (
    <div className="shell" data-drawer={drawer}>
      <Sidebar />
      <div className="shell-scrim" onClick={() => setDrawer(false)} />
      <main className="sheet">
        <div className="mobile-bar">
          <button className="btn btn-ghost btn-icon" onClick={() => setDrawer(true)} aria-label="Open navigation">
            <MenuIcon />
          </button>
          <Logo size={22} />
          <span className="spacer" />
          <NotificationsBell />
        </div>
        <DemoBanner />
        <Outlet />
      </main>
    </div>
  );
}

function DemoBanner() {
  const { demo } = useInstance().instance;
  if (!demo) return null;
  return (
    <div className="demo-banner" role="note">
      <b>Vitrine demo</b>
      {demo.notice && <span>· {demo.notice}</span>}
      <span>·</span>
      <a href="https://github.com/qjoly/vitrine" target="_blank" rel="noopener noreferrer">
        Self-host it →
      </a>
    </div>
  );
}

const NAV = [
  { to: "/", label: "Home", icon: House, end: true, members: true },
  { to: "/shared", label: "Shared with me", icon: Users },
  { to: "/explore", label: "Explore", icon: Compass, members: true },
  { to: "/favorites", label: "Favorites", icon: Star },
  { to: "/templates", label: "Templates", icon: LayoutTemplate, members: true },
];

function Sidebar() {
  const palette = usePalette();
  const user = useUser();
  const guest = user.role === "guest";
  const [tags, setTags] = useState<{ tag: string; count: number }[]>([]);
  const loc = useLocation();

  useEffect(() => {
    api
      .tags()
      .then((t) => setTags(t.slice(0, 12)))
      .catch(() => {});
  }, [loc.pathname]);

  return (
    <aside className="sidebar">
      <div className="sidebar-top">
        <NavLink to="/" className="sidebar-brand" aria-label="Home">
          <Logo size={24} />
        </NavLink>
        <span className="spacer" />
        <NotificationsBell />
      </div>
      <button className="sidebar-search" onClick={palette.open}>
        <Search />
        <span>Search</span>
        <span className="kbd">{modKey}K</span>
      </button>
      {!guest && (
        <NavLink to="/new" className="btn btn-dark btn-block sidebar-new">
          <Plus /> New artifact
        </NavLink>
      )}

      <nav className="sidebar-nav" aria-label="Main">
        {NAV.filter((n) => !(guest && n.members)).map(({ to, label, icon: I, end }) => (
          <NavLink key={to} to={to} end={end} className="nav-item">
            <I />
            <span>{label}</span>
          </NavLink>
        ))}
      </nav>

      <SpacesNav guest={guest} />

      {tags.length > 0 && (
        <div className="sidebar-section">
          <div className="sidebar-label">Tags</div>
          <nav className="sidebar-nav" aria-label="Tags">
            {tags.map((t) => (
              <NavLink key={t.tag} to={`/tags/${encodeURIComponent(t.tag)}`} className="nav-item nav-tag">
                <Hash />
                <span className="truncate">{t.tag}</span>
                <span className="nav-count">{t.count}</span>
              </NavLink>
            ))}
          </nav>
        </div>
      )}

      <div className="spacer" />
      <nav className="sidebar-nav" aria-label="Secondary">
        <NavLink to="/settings/connect" className="nav-item">
          <Plug />
          <span>Connect AI</span>
        </NavLink>
        {user.role === "admin" && (
          <NavLink to="/admin" className="nav-item">
            <Shield />
            <span>Administration</span>
          </NavLink>
        )}
        <NavLink to="/trash" className="nav-item">
          <Trash />
          <span>Trash</span>
        </NavLink>
      </nav>
      <UserMenu />
    </aside>
  );
}

function SpacesNav({ guest }: { guest: boolean }) {
  const { spaces, reload } = useSpaces();
  const [creating, setCreating] = useState(false);
  const nav = useNavigate();
  if (guest && spaces.length === 0) return null;
  return (
    <div className="sidebar-section">
      <div className="sidebar-label sidebar-label-row">
        <span>Spaces</span>
        {!guest && (
          <button className="sidebar-label-btn" onClick={() => setCreating(true)} aria-label="New space" title="New space">
            <Plus />
          </button>
        )}
      </div>
      <nav className="sidebar-nav" aria-label="Spaces">
        {spaces.map((s) => (
          <NavLink key={s.id} to={`/s/${s.id}`} className="nav-item nav-space">
            {s.icon ? <span className="nav-emoji">{s.icon}</span> : <Boxes />}
            <span className="truncate">{s.name}</span>
          </NavLink>
        ))}
        {spaces.length === 0 && (
          <button className="nav-item nav-ghost" onClick={() => setCreating(true)}>
            <Plus />
            <span>New space</span>
          </button>
        )}
      </nav>
      {creating && (
        <SpaceFormDialog
          onClose={() => setCreating(false)}
          onSaved={(s) => {
            setCreating(false);
            reload();
            nav(`/s/${s.id}`);
          }}
        />
      )}
    </div>
  );
}

function UserMenu() {
  const user = useUser();
  const { logout } = useAuth();
  const { mode, setMode } = useTheme();
  const modes: { m: ThemeMode; icon: typeof Sun; label: string }[] = [
    { m: "light", icon: Sun, label: "Light" },
    { m: "dark", icon: Moon, label: "Dark" },
    { m: "system", icon: Monitor, label: "System" },
  ];
  return (
    <Menu
      width={236}
      trigger={(p) => (
        <button {...p} className="sidebar-user">
          <Avatar user={user} size={28} />
          <span className="sidebar-user-text">
            <span className="truncate">{user.name || user.email}</span>
            <span className="truncate faint">{user.email}</span>
          </span>
          <ChevronsUpDown className="faint" />
        </button>
      )}
    >
      <MenuLabel>Theme</MenuLabel>
      <div className="menu-theme">
        {modes.map(({ m, icon: I, label }) => (
          <button key={m} aria-pressed={mode === m} onClick={() => setMode(m)} title={label}>
            <I />
            <span>{label}</span>
          </button>
        ))}
      </div>
      <MenuSeparator />
      <MenuItem icon={<Settings />} href="/settings">
        Settings
      </MenuItem>
      <MenuItem icon={<Plug />} href="/settings/connect">
        Connect AI
      </MenuItem>
      {user.role === "admin" && (
        <MenuItem icon={<Shield />} href="/admin">
          Administration
        </MenuItem>
      )}
      <MenuSeparator />
      <MenuItem icon={<LogOut />} onSelect={logout}>
        Sign out
      </MenuItem>
    </Menu>
  );
}
