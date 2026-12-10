import { useState } from "react";
import type { UserRef } from "../api";
import { colorFor } from "../lib/hash";
import { initials } from "../lib/format";

export function Avatar({ user, size = 24, title }: { user: Partial<UserRef> | null | undefined; size?: number; title?: string }) {
  const [broken, setBroken] = useState(false);
  const name = user?.name || user?.email || "Unknown";
  const style = { "--size": `${size}px`, background: colorFor(user?.id || name) } as React.CSSProperties;
  return (
    <span className="avatar" style={style} title={title ?? name} aria-label={name}>
      {user?.avatar_url && !broken ? (
        <img src={user.avatar_url} alt="" onError={() => setBroken(true)} referrerPolicy="no-referrer" />
      ) : (
        initials(user?.name ?? "", user?.email ?? "")
      )}
    </span>
  );
}
