import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from "react";
import { api, type Space } from "../api";

type Ctx = { spaces: Space[]; loaded: boolean; reload: () => void };

const SpacesContext = createContext<Ctx>({ spaces: [], loaded: false, reload: () => {} });

// SpacesProvider keeps the caller's spaces for the sidebar and the pages that change them.
export function SpacesProvider({ children }: { children: ReactNode }) {
  const [spaces, setSpaces] = useState<Space[]>([]);
  const [loaded, setLoaded] = useState(false);
  const reload = useCallback(() => {
    api
      .spaces()
      .then(setSpaces)
      .catch(() => {})
      .finally(() => setLoaded(true));
  }, []);
  useEffect(reload, [reload]);
  return <SpacesContext.Provider value={{ spaces, loaded, reload }}>{children}</SpacesContext.Provider>;
}

export const useSpaces = () => useContext(SpacesContext);
