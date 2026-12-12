import { useEffect, useState } from "react";
import { Navigate, useSearchParams } from "react-router";
import { ArrowRight, CircleExclamationPoint, KeyRound } from "lucide-react";
import { api, errorMessage } from "../api";
import { LogoMark } from "../components/Logo";
import { useAuth } from "../lib/auth";
import { useInstance } from "../lib/instance";

const OIDC_ERRORS: Record<string, string> = {
  access_denied: "Sign-in was cancelled.",
  not_allowed: "Your account is not allowed to use this workspace.",
  disabled: "This account has been disabled. Contact an administrator.",
  oidc_failed: "Single sign-on failed. Please try again.",
  state: "Your sign-in session expired. Please try again.",
};

function safeNext(n: string | null): string {
  if (!n || !n.startsWith("/") || n.startsWith("//")) return "/";
  return n;
}

export default function Login() {
  const { instance, loaded } = useInstance();
  const { user, setUser } = useAuth();
  const [params] = useSearchParams();
  const next = safeNext(params.get("next"));
  const [mode, setMode] = useState<"signin" | "signup">(params.get("mode") === "signup" ? "signup" : "signin");
  const [email, setEmail] = useState("");
  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(() => {
    const e = params.get("error");
    return e ? (OIDC_ERRORS[e] ?? e) : null;
  });

  const oidcHref = `/auth/oidc/login?next=${encodeURIComponent(next)}`;
  const autoRedirect = loaded && instance.oidc.enabled && instance.oidc.auto_redirect && !params.get("local") && !params.get("error");

  useEffect(() => {
    if (autoRedirect && !user) window.location.assign(oidcHref);
  }, [autoRedirect, user, oidcHref]);

  if (user) {
    // OAuth consent and other server routes need a full navigation.
    if (next.startsWith("/oauth/") && !next.startsWith("/oauth/consent")) {
      window.location.assign(next);
      return null;
    }
    return <Navigate to={next} replace />;
  }

  const signIn = async (run: () => ReturnType<typeof api.login>) => {
    setBusy(true);
    setError(null);
    try {
      setUser(await run());
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };
  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    signIn(() => (mode === "signin" ? api.login(email, password) : api.signup(email, name, password)));
  };

  const name_ = instance.name || "Vitrine";
  const demo = mode === "signin" ? instance.demo : undefined;

  return (
    <div className="login">
      <section className="login-panel">
        <div className="login-brand">
          {instance.logo_url ? <img src={instance.logo_url} alt="" width={30} height={30} /> : <LogoMark size={30} />}
          <span>{name_}</span>
        </div>

        <div className="login-form-wrap">
          <h1 className="display login-title">{demo ? "Try Vitrine" : mode === "signin" ? "Welcome back" : "Create your account"}</h1>
          <p className="login-sub">
            {demo
              ? "A sample team workspace with pages, versions and comments, shared by every visitor."
              : mode === "signin"
                ? `Sign in to ${name_} to see what your team and your AI have been building.`
                : `Join ${name_} and start publishing pages from any AI assistant.`}
          </p>

          {error && (
            <div className="callout danger login-error" role="alert">
              <CircleExclamationPoint />
              <span>{error}</span>
            </div>
          )}

          {demo && (
            <div className="login-demo">
              <p>
                <b>This is the Vitrine demo.</b> Sign in as <code>{demo.email}</code> / <code>{demo.password}</code>.{demo.notice && ` ${demo.notice}`}
              </p>
              <button type="button" className="btn btn-primary btn-lg btn-block" disabled={busy} onClick={() => signIn(() => api.login(demo.email, demo.password))}>
                Enter the demo
                <ArrowRight />
              </button>
            </div>
          )}
          {demo && instance.password_login && (
            <div className="login-or">
              <span>or sign in with your own account</span>
            </div>
          )}

          {instance.oidc.enabled && mode === "signin" && (
            <a className="btn btn-dark btn-lg btn-block login-sso" href={oidcHref}>
              <KeyRound />
              Continue with {instance.oidc.name || "SSO"}
            </a>
          )}

          {instance.oidc.enabled && instance.password_login && mode === "signin" && (
            <div className="login-or">
              <span>or</span>
            </div>
          )}

          {(instance.password_login || mode === "signup") && (
            <form className="stack login-form" onSubmit={submit}>
              {mode === "signup" && (
                <div className="field">
                  <label htmlFor="name">Full name</label>
                  <input id="name" className="input input-lg" autoComplete="name" value={name} onChange={(e) => setName(e.target.value)} required />
                </div>
              )}
              <div className="field">
                <label htmlFor="email">Email</label>
                <input
                  id="email"
                  className="input input-lg"
                  type="email"
                  autoComplete="email"
                  placeholder="you@company.com"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  required
                  autoFocus={!instance.oidc.enabled && !demo}
                />
              </div>
              <div className="field">
                <label htmlFor="password">Password</label>
                <input
                  id="password"
                  className="input input-lg"
                  type="password"
                  autoComplete={mode === "signin" ? "current-password" : "new-password"}
                  minLength={mode === "signup" ? 8 : undefined}
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  required
                />
              </div>
              <button className={`btn btn-lg btn-block ${demo ? "btn-secondary" : "btn-primary"}`} disabled={busy}>
                {busy && !demo ? <span className="spinner" style={{ borderTopColor: "#fff" }} /> : <>{mode === "signin" ? "Sign in" : "Create account"}<ArrowRight /></>}
              </button>
            </form>
          )}

          {instance.signup && (
            <p className="login-switch">
              {mode === "signin" ? (
                <>
                  New here?{" "}
                  <button type="button" onClick={() => setMode("signup")}>
                    Create an account
                  </button>
                </>
              ) : (
                <>
                  Already have an account?{" "}
                  <button type="button" onClick={() => setMode("signin")}>
                    Sign in
                  </button>
                </>
              )}
            </p>
          )}
        </div>

        <footer className="login-foot">
          <span>Self-hosted with Vitrine{instance.version ? ` ${instance.version}` : ""}</span>
        </footer>
      </section>

      <section className="login-art" aria-hidden="true">
        <div className="login-art-inner">
          <p className="display login-quote">
            Where your team’s
            <br />
            <em>AI-made pages</em> live.
          </p>
          <div className="collage">
            <MiniDashboard />
            <MiniDoc />
            <MiniChart />
            <div className="collage-chip c1">
              <span className="dot-live" /> v12 published · Claude Code
            </div>
            <div className="collage-chip c2">💬 3 comments resolved</div>
          </div>
        </div>
      </section>
    </div>
  );
}

function Frame({ className, title, children }: { className: string; title: string; children: React.ReactNode }) {
  return (
    <div className={`mini ${className}`}>
      <div className="mini-bar">
        <i />
        <i />
        <i />
        <span>{title}</span>
      </div>
      <div className="mini-body">{children}</div>
    </div>
  );
}

function MiniDashboard() {
  const bars = [38, 62, 48, 80, 56, 92, 70];
  return (
    <Frame className="m-dash" title="Q4 pipeline">
      <div className="mini-stats">
        <div>
          <b>€2.4M</b>
          <span>Pipeline</span>
        </div>
        <div>
          <b>+18%</b>
          <span>vs. Q3</span>
        </div>
        <div>
          <b>142</b>
          <span>Deals</span>
        </div>
      </div>
      <div className="mini-bars">
        {bars.map((h, i) => (
          <span key={i} style={{ height: `${h}%` }} className={i === 5 ? "hot" : ""} />
        ))}
      </div>
    </Frame>
  );
}

function MiniDoc() {
  return (
    <Frame className="m-doc" title="Incident review">
      <div className="mini-doc">
        <b className="display">Postmortem — API latency</b>
        <span style={{ width: "92%" }} />
        <span style={{ width: "84%" }} />
        <span style={{ width: "88%" }} />
        <span style={{ width: "40%" }} />
        <div className="mini-callout" />
        <span style={{ width: "76%" }} />
        <span style={{ width: "64%" }} />
      </div>
    </Frame>
  );
}

function MiniChart() {
  return (
    <Frame className="m-chart" title="Adoption">
      <svg viewBox="0 0 200 90" className="mini-line">
        <defs>
          <linearGradient id="lg" x1="0" x2="0" y1="0" y2="1">
            <stop offset="0" stopColor="var(--accent)" stopOpacity=".28" />
            <stop offset="1" stopColor="var(--accent)" stopOpacity="0" />
          </linearGradient>
        </defs>
        <path d="M0 78 C30 72 40 60 60 58 S95 40 115 42 150 18 200 10 V90 H0Z" fill="url(#lg)" />
        <path d="M0 78 C30 72 40 60 60 58 S95 40 115 42 150 18 200 10" fill="none" stroke="var(--accent)" strokeWidth="2.5" strokeLinecap="round" />
        <circle cx="200" cy="10" r="0" />
      </svg>
    </Frame>
  );
}
