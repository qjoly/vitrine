import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import { api, type Instance } from "../api";

const origin = typeof window !== "undefined" ? window.location.origin : "";

export const DEFAULT_INSTANCE: Instance = {
  name: "Vitrine",
  version: "",
  public_url: origin,
  content_url: origin,
  mcp_url: `${origin}/mcp`,
  accent_color: "#E2553A",
  logo_url: "",
  password_login: true,
  signup: false,
  oidc: { enabled: false, name: "SSO", auto_redirect: false },
  ai_enabled: false,
  allow_public: true,
  email_enabled: false,
};

type Ctx = { instance: Instance; loaded: boolean; failed: boolean; refresh: () => void; setAccent: (c: string) => void };
const InstanceContext = createContext<Ctx | null>(null);

export function applyAccent(color: string) {
  if (color && /^#|^rgb|^hsl|^oklch/i.test(color)) document.documentElement.style.setProperty("--accent", color);
  else document.documentElement.style.removeProperty("--accent");
}

export function InstanceProvider({ children }: { children: ReactNode }) {
  const [instance, setInstance] = useState<Instance>(DEFAULT_INSTANCE);
  const [loaded, setLoaded] = useState(false);
  const [failed, setFailed] = useState(false);
  const [tick, setTick] = useState(0);

  useEffect(() => {
    api
      .instance()
      .then((i) => {
        const merged = { ...DEFAULT_INSTANCE, ...i, oidc: { ...DEFAULT_INSTANCE.oidc, ...(i.oidc ?? {}) } };
        setInstance(merged);
        setFailed(false);
        applyAccent(merged.accent_color);
        document.title = merged.name || "Vitrine";
      })
      .catch(() => setFailed(true))
      .finally(() => setLoaded(true));
  }, [tick]);

  return (
    <InstanceContext.Provider value={{ instance, loaded, failed, refresh: () => setTick((t) => t + 1), setAccent: applyAccent }}>
      {children}
    </InstanceContext.Provider>
  );
}

export function useInstance(): Ctx {
  const c = useContext(InstanceContext);
  if (!c) throw new Error("useInstance outside InstanceProvider");
  return c;
}
