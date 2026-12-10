import { useEffect, useState } from "react";
import { CircleExclamationPoint, Database, Eye, MessageSquare, PencilLine, Plug } from "lucide-react";
import { ApiError, api, errorMessage } from "../api";
import { Avatar } from "../components/Avatar";
import { LogoMark } from "../components/Logo";
import { loginUrl, useAuth } from "../lib/auth";
import { useInstance } from "../lib/instance";

export default function OAuthConsent() {
  const query = window.location.search.replace(/^\?/, "");
  const { user, loading, logout } = useAuth();
  const { instance } = useInstance();
  const [info, setInfo] = useState<{ client_name: string; redirect_uri: string; scope: string } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState<"approve" | "deny" | null>(null);

  useEffect(() => {
    if (loading) return;
    if (!user) {
      window.location.assign(loginUrl());
      return;
    }
    api
      .oauthInfo(query)
      .then(setInfo)
      .catch((e) => {
        if (e instanceof ApiError && e.status === 401) window.location.assign(loginUrl());
        else setError(errorMessage(e));
      });
  }, [loading, user, query]);

  const decide = async (approve: boolean) => {
    setBusy(approve ? "approve" : "deny");
    try {
      const r = await api.oauthDecide(query, approve);
      window.location.assign(r.redirect);
    } catch (e) {
      setError(errorMessage(e));
      setBusy(null);
    }
  };

  let host = "";
  try {
    host = info ? new URL(info.redirect_uri).host : "";
  } catch {
    host = info?.redirect_uri ?? "";
  }

  return (
    <div className="consent">
      <div className="consent-card">
        <div className="consent-logos">
          <span className="consent-app">
            <Plug />
          </span>
          <span className="consent-dots">
            <i />
            <i />
            <i />
          </span>
          {instance.logo_url ? <img src={instance.logo_url} alt="" width={44} height={44} /> : <LogoMark size={44} />}
        </div>

        {error ? (
          <div className="stack" style={{ alignItems: "center", textAlign: "center" }}>
            <h1>Authorization failed</h1>
            <div className="callout danger">
              <CircleExclamationPoint />
              <span>{error}</span>
            </div>
          </div>
        ) : !info ? (
          <div className="stack" style={{ alignItems: "center" }}>
            <div className="skeleton" style={{ width: 260, height: 24 }} />
            <div className="skeleton" style={{ width: 200, height: 14 }} />
          </div>
        ) : (
          <>
            <h1>
              <b>{info.client_name || "An application"}</b> wants to access your {instance.name || "Vitrine"} account
            </h1>
            {user && (
              <div className="consent-user">
                <Avatar user={user} size={22} />
                <span>{user.email}</span>
                <button onClick={logout}>Not you?</button>
              </div>
            )}
            <ul className="consent-scopes">
              <li>
                <Eye /> Read the artifacts you can access
              </li>
              <li>
                <PencilLine /> Create, update and share artifacts on your behalf
              </li>
              <li>
                <MessageSquare /> Read and reply to comments
              </li>
              <li>
                <Database /> Read and write artifact data
              </li>
            </ul>
            <p className="consent-redirect faint">
              You will be redirected to <span className="mono">{host}</span>. You can disconnect it anytime from Settings → Access tokens.
            </p>
            <div className="consent-actions">
              <button className="btn btn-secondary btn-lg" onClick={() => decide(false)} disabled={!!busy}>
                Deny
              </button>
              <button className="btn btn-primary btn-lg" onClick={() => decide(true)} disabled={!!busy}>
                {busy === "approve" ? "Approving…" : "Approve"}
              </button>
            </div>
          </>
        )}
      </div>
    </div>
  );
}
