import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from "react";
import { Navigate, useLocation } from "react-router";
import { ApiError, api, setUnauthorizedHandler, type User } from "../api";

type Ctx = { user: User | null; loading: boolean; refresh: () => Promise<void>; setUser: (u: User | null) => void; logout: () => Promise<void> };
const AuthContext = createContext<Ctx | null>(null);

export function loginUrl(next?: string): string {
  const n = next ?? window.location.pathname + window.location.search;
  return n && n !== "/" ? `/login?next=${encodeURIComponent(n)}` : "/login";
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null);
  const [loading, setLoading] = useState(true);

  const refresh = useCallback(async () => {
    try {
      setUser(await api.me());
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) setUser(null);
      else setUser(null);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    refresh();
  }, [refresh]);

  useEffect(() => {
    setUnauthorizedHandler(() => {
      setUser(null);
      if (!window.location.pathname.startsWith("/login")) window.location.assign(loginUrl());
    });
  }, []);

  const logout = useCallback(async () => {
    try {
      await api.logout();
    } finally {
      setUser(null);
      window.location.assign("/login");
    }
  }, []);

  return <AuthContext.Provider value={{ user, loading, refresh, setUser, logout }}>{children}</AuthContext.Provider>;
}

export function useAuth(): Ctx {
  const c = useContext(AuthContext);
  if (!c) throw new Error("useAuth outside AuthProvider");
  return c;
}

export function useUser(): User {
  const { user } = useAuth();
  if (!user) throw new Error("useUser without a signed-in user");
  return user;
}

export function RequireAuth({ children, admin }: { children: ReactNode; admin?: boolean }) {
  const { user, loading } = useAuth();
  const loc = useLocation();
  if (loading) return <BootScreen />;
  if (!user) return <Navigate to={loginUrl(loc.pathname + loc.search)} replace />;
  if (admin && user.role !== "admin") return <Navigate to="/" replace />;
  return <>{children}</>;
}

// OptionalAuth also lets signed-out visitors in; the page sends them to sign in when the API refuses them.
export function OptionalAuth({ children }: { children: ReactNode }) {
  const { loading } = useAuth();
  if (loading) return <BootScreen />;
  return <>{children}</>;
}

export function BootScreen() {
  return (
    <div style={{ height: "100%", display: "grid", placeItems: "center" }}>
      <div className="spinner" aria-label="Loading" />
    </div>
  );
}
