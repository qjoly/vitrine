import { useEffect, useState } from "react";
import { NavLink, Navigate, useParams } from "react-router";
import { Bell, Check, Copy, Download, ExternalLink, Info, KeyRound, Monitor, Moon, Palette, Plug, Plus, Sun, Trash, User } from "lucide-react";
import { api, errorMessage, type NotifyPrefs, type Token, type WebhookFormat } from "../../api";
import { Avatar } from "../../components/Avatar";
import { confirm } from "../../components/Confirm";
import { Segmented, Switch } from "../../components/Controls";
import { Modal } from "../../components/Modal";
import { useAuth, useUser } from "../../lib/auth";
import { copyText } from "../../lib/clipboard";
import { formatDate, relativeTime } from "../../lib/format";
import { useInstance } from "../../lib/instance";
import { useTheme, type ThemeMode } from "../../lib/theme";
import { useToast } from "../../lib/toast";
import { DigestSection } from "./Digest";

const TABS = [
  { id: "profile", label: "Profile", icon: User },
  { id: "appearance", label: "Appearance", icon: Palette },
  { id: "notifications", label: "Notifications", icon: Bell },
  { id: "tokens", label: "Access tokens", icon: KeyRound },
  { id: "connect", label: "Connect AI", icon: Plug },
  { id: "about", label: "About", icon: Info },
];

export default function Settings() {
  const { tab = "profile" } = useParams();
  if (!TABS.some((t) => t.id === tab)) return <Navigate to="/settings" replace />;
  return (
    <div className="page page-narrow">
      <header className="page-head simple">
        <div>
          <h1 className="display page-display">Settings</h1>
        </div>
      </header>
      <nav className="tabs" aria-label="Settings sections">
        {TABS.map(({ id, label, icon: I }) => (
          <NavLink key={id} to={id === "profile" ? "/settings" : `/settings/${id}`} end aria-current={tab === id ? "page" : undefined}>
            <I /> {label}
          </NavLink>
        ))}
      </nav>
      <div className="settings-body">
        {tab === "profile" && <Profile />}
        {tab === "appearance" && <Appearance />}
        {tab === "notifications" && <Notifications />}
        {tab === "tokens" && <Tokens />}
        {tab === "connect" && <Connect />}
        {tab === "about" && <About />}
      </div>
    </div>
  );
}

function Section({ title, desc, children }: { title: string; desc?: React.ReactNode; children: React.ReactNode }) {
  return (
    <section className="setting">
      <div className="setting-label">
        <h3>{title}</h3>
        {desc && <p className="muted">{desc}</p>}
      </div>
      <div className="setting-control">{children}</div>
    </section>
  );
}

function Profile() {
  const user = useUser();
  const { setUser } = useAuth();
  const toast = useToast();
  const [name, setName] = useState(user.name);
  const [avatar, setAvatar] = useState(user.avatar_url);
  const [cur, setCur] = useState("");
  const [next, setNext] = useState("");
  const [busy, setBusy] = useState(false);

  const save = async () => {
    setBusy(true);
    try {
      setUser(await api.updateMe({ name: name.trim(), avatar_url: avatar.trim() }));
      toast.success("Profile saved");
    } catch (e) {
      toast.error(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  const changePw = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      await api.changePassword(cur, next);
      setCur("");
      setNext("");
      toast.success("Password changed");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <>
      <Section title="Your profile" desc="How you appear on artifacts, comments and versions.">
        <div className="profile-card">
          <Avatar user={{ ...user, name, avatar_url: avatar }} size={56} />
          <div className="stack" style={{ flex: 1 }}>
            <div className="field">
              <label htmlFor="pname">Name</label>
              <input id="pname" className="input" value={name} onChange={(e) => setName(e.target.value)} />
            </div>
            <div className="field">
              <label htmlFor="pavatar">Avatar URL</label>
              <input id="pavatar" className="input" placeholder="https://…" value={avatar} onChange={(e) => setAvatar(e.target.value)} />
            </div>
            <div className="field">
              <label>Email</label>
              <input className="input" value={user.email} disabled />
              <span className="hint">
                {user.auth === "oidc" ? "Managed by your identity provider." : "Signed in with email and password."} {user.groups.length > 0 && <>Groups: {user.groups.join(", ")}.</>}
              </span>
            </div>
            <div>
              <button className="btn btn-primary" onClick={save} disabled={busy || (name === user.name && avatar === user.avatar_url)}>
                Save changes
              </button>
            </div>
          </div>
        </div>
      </Section>
      {user.auth === "password" && (
        <Section title="Password" desc="Use at least 8 characters.">
          <form className="stack" onSubmit={changePw} style={{ maxWidth: 360 }}>
            <div className="field">
              <label htmlFor="cpw">Current password</label>
              <input id="cpw" type="password" className="input" autoComplete="current-password" value={cur} onChange={(e) => setCur(e.target.value)} required />
            </div>
            <div className="field">
              <label htmlFor="npw">New password</label>
              <input id="npw" type="password" className="input" autoComplete="new-password" minLength={8} value={next} onChange={(e) => setNext(e.target.value)} required />
            </div>
            <div>
              <button className="btn btn-secondary">Change password</button>
            </div>
          </form>
        </Section>
      )}
    </>
  );
}

function Appearance() {
  const { mode, setMode } = useTheme();
  const opts: { m: ThemeMode; label: string; icon: typeof Sun }[] = [
    { m: "light", label: "Light", icon: Sun },
    { m: "dark", label: "Dark", icon: Moon },
    { m: "system", label: "System", icon: Monitor },
  ];
  return (
    <Section title="Theme" desc="Artifacts receive your theme too, so pages that support it follow along.">
      <div className="theme-cards">
        {opts.map(({ m, label, icon: I }) => (
          <button key={m} className="theme-card" aria-pressed={mode === m} onClick={() => setMode(m)}>
            <span className={`theme-preview ${m}`}>
              <span className="tp-side" />
              <span className="tp-main">
                <span />
                <span />
                <span />
              </span>
            </span>
            <span className="row">
              <I size={14} /> {label}
              {mode === m && <Check size={14} className="theme-check" />}
            </span>
          </button>
        ))}
      </div>
    </Section>
  );
}

function Notifications() {
  const toast = useToast();
  const [prefs, setPrefs] = useState<NotifyPrefs | null>(null);
  useEffect(() => {
    api
      .notifyPrefs()
      .then(setPrefs)
      .catch((e) => toast.error(errorMessage(e)));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  const setEmail = async (email: boolean) => {
    try {
      setPrefs(await api.saveNotifyPrefs({ email }));
    } catch (e) {
      toast.error(errorMessage(e));
    }
  };
  return (
    <>
      <Section
        title="What you hear about"
        desc="New comments on artifacts you own or follow, replies in your threads, new versions of artifacts you follow, and artifacts shared with you."
      >
        <p className="muted">Follow or unfollow any artifact from its ⋯ menu. You follow artifacts you own until you unfollow them.</p>
      </Section>
      <Section
        title="Email"
        desc={prefs && !prefs.email_available ? "This instance has no mail server, so notifications stay in the app." : "Get an email for each new notification."}
      >
        <Switch checked={!!prefs?.email && prefs.email_available} disabled={!prefs?.email_available} onChange={setEmail} label="Email me" />
      </Section>
      <DigestSection prefs={prefs} onSaved={setPrefs} />
      <Section
        title="Webhook"
        desc={
          prefs && !prefs.webhook_available
            ? "Webhooks are not available on this account."
            : "Post each new notification to Slack, Mattermost, Google Chat, Discord, ntfy or your own endpoint."
        }
      >
        {prefs?.webhook_available && <WebhookForm prefs={prefs} onSaved={setPrefs} />}
      </Section>
    </>
  );
}

const FORMATS: { value: WebhookFormat; label: string }[] = [
  { value: "chat", label: "Slack, Mattermost, Google Chat" },
  { value: "discord", label: "Discord" },
  { value: "text", label: "ntfy (plain text)" },
  { value: "json", label: "JSON (signed)" },
];

// guessFormat picks the format a webhook URL most likely expects.
function guessFormat(url: string): WebhookFormat {
  if (/hooks\.slack\.com|chat\.googleapis\.com|mattermost|rocket/i.test(url)) return "chat";
  if (/discord(app)?\.com\/api\/webhooks/i.test(url)) return "discord";
  if (/ntfy/i.test(url)) return "text";
  return "json";
}

function WebhookForm({ prefs, onSaved }: { prefs: NotifyPrefs; onSaved: (p: NotifyPrefs) => void }) {
  const toast = useToast();
  const saved = prefs.webhook;
  const [url, setUrl] = useState(saved?.url ?? "");
  const [format, setFormat] = useState<WebhookFormat>(saved?.format ?? "json");
  const [picked, setPicked] = useState(!!saved);
  const [busy, setBusy] = useState(false);
  const dirty = url.trim() !== (saved?.url ?? "") || (!!url.trim() && format !== (saved?.format ?? "json"));

  const run = async (fn: () => Promise<void>) => {
    setBusy(true);
    try {
      await fn();
    } catch (e) {
      toast.error(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };
  const save = () =>
    run(async () => {
      onSaved(await api.saveNotifyPrefs({ webhook_url: url.trim(), webhook_format: format }));
      toast.success(url.trim() ? "Webhook saved" : "Webhook removed");
    });
  const test = () =>
    run(async () => {
      const status = await api.testWebhook();
      onSaved(await api.notifyPrefs());
      if (status.startsWith("2")) toast.success(`Test sent · ${status}`);
      else toast.error(`Test failed · ${status}`);
    });
  const remove = () =>
    run(async () => {
      onSaved(await api.saveNotifyPrefs({ webhook_url: "" }));
      setUrl("");
      setPicked(false);
      toast.success("Webhook removed");
    });
  const ok = saved?.status.startsWith("2");

  return (
    <div className="stack" style={{ maxWidth: 460 }}>
      <div className="field">
        <label htmlFor="whurl">URL</label>
        <input
          id="whurl"
          className="input"
          placeholder="https://hooks.slack.com/services/…"
          value={url}
          onChange={(e) => {
            setUrl(e.target.value);
            if (!picked) setFormat(guessFormat(e.target.value));
          }}
        />
      </div>
      <div className="field">
        <label htmlFor="whfmt">Format</label>
        <select
          id="whfmt"
          className="select"
          value={format}
          onChange={(e) => {
            setFormat(e.target.value as WebhookFormat);
            setPicked(true);
          }}
        >
          {FORMATS.map((f) => (
            <option key={f.value} value={f.value}>
              {f.label}
            </option>
          ))}
        </select>
      </div>
      {saved?.secret && saved.format === "json" && (
        <div className="field">
          <label>Signing secret</label>
          <div className="row">
            <code className="mono truncate" style={{ flex: 1 }}>
              {saved.secret}
            </code>
            <button className="btn btn-ghost btn-icon btn-sm" onClick={() => copyText(saved.secret).then(() => toast.success("Secret copied"))} aria-label="Copy secret">
              <Copy />
            </button>
          </div>
          <span className="hint">Each body is signed: X-Vitrine-Signature: sha256=HMAC-SHA256(secret, body).</span>
        </div>
      )}
      {saved?.status && (
        <span className={ok ? "muted" : "webhook-error"}>
          Last delivery: {saved.status}
          {saved.at && ` · ${relativeTime(saved.at)}`}
        </span>
      )}
      <div className="row">
        <button className="btn btn-primary" onClick={save} disabled={busy || !dirty}>
          Save
        </button>
        {saved && !dirty && (
          <button className="btn btn-secondary" onClick={test} disabled={busy}>
            Send test
          </button>
        )}
        {saved && (
          <button className="btn btn-danger-ghost" onClick={remove} disabled={busy}>
            Remove
          </button>
        )}
      </div>
    </div>
  );
}

function Tokens() {
  const toast = useToast();
  const [tokens, setTokens] = useState<Token[] | null>(null);
  const [creating, setCreating] = useState(false);

  const load = () =>
    api
      .tokens()
      .then(setTokens)
      .catch(() => setTokens([]));
  useEffect(() => {
    load();
  }, []);

  const revoke = async (t: Token) => {
    const ok = await confirm({
      title: t.kind === "oauth" ? `Disconnect ${t.client_name || t.name}?` : `Revoke “${t.name}”?`,
      message: "Anything using it will immediately lose access.",
      confirmLabel: t.kind === "oauth" ? "Disconnect" : "Revoke",
      danger: true,
    });
    if (!ok) return;
    try {
      await api.revokeToken(t.id);
      setTokens((l) => (l ?? []).filter((x) => x.id !== t.id));
    } catch (e) {
      toast.error(errorMessage(e));
    }
  };

  const pats = tokens?.filter((t) => t.kind === "pat") ?? [];
  const apps = tokens?.filter((t) => t.kind === "oauth") ?? [];

  return (
    <>
      <Section
        title="Personal access tokens"
        desc={
          <>
            For MCP clients configured with a header, servers without a browser, scripts and the CLI. Tokens act as you, with your permissions.
          </>
        }
      >
        <div className="stack">
          <div>
            <button className="btn btn-secondary" onClick={() => setCreating(true)}>
              <Plus /> New token
            </button>
          </div>
          <TokenTable tokens={pats} loading={!tokens} onRevoke={revoke} empty="No personal tokens yet." />
        </div>
      </Section>
      <Section title="Connected apps" desc="AI clients you approved through the sign-in flow (OAuth).">
        <TokenTable tokens={apps} loading={!tokens} onRevoke={revoke} empty="No connected apps yet." apps />
      </Section>
      <NewToken open={creating} onClose={() => setCreating(false)} onCreated={load} />
    </>
  );
}

function useMcpUrl() {
  const { instance } = useInstance();
  return instance.mcp_url || `${location.origin}/mcp`;
}

// Creates a personal access token, then shows it once with ready-to-paste MCP setups.
function NewToken({ open, onClose, onCreated, defaultName = "", defaultDays = "90" }: { open: boolean; onClose: () => void; onCreated?: () => void; defaultName?: string; defaultDays?: string }) {
  const toast = useToast();
  const mcp = useMcpUrl();
  const [name, setName] = useState(defaultName);
  const [days, setDays] = useState(defaultDays);
  const [secret, setSecret] = useState<string | null>(null);

  useEffect(() => {
    if (open) {
      setName(defaultName);
      setDays(defaultDays);
    }
  }, [open, defaultName, defaultDays]);

  const create = async (e: React.FormEvent) => {
    e.preventDefault();
    try {
      const r = await api.createToken(name.trim() || "Token", days === "0" ? undefined : Number(days));
      setSecret(r.secret);
      onClose();
      onCreated?.();
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const auth = `Authorization: Bearer ${secret}`;
  const json = JSON.stringify({ mcpServers: { vitrine: { type: "http", url: mcp, headers: { Authorization: `Bearer ${secret}` } } } }, null, 2);
  const check = `curl -s ${mcp} -H "${auth}" \\\n  -H "Content-Type: application/json" -H "Accept: application/json, text/event-stream" \\\n  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}'`;

  return (
    <>
      <Modal
        open={open}
        onClose={onClose}
        title="New access token"
        description="Give it a name you will recognize later."
        footer={
          <>
            <button className="btn btn-secondary" onClick={onClose}>
              Cancel
            </button>
            <button className="btn btn-primary" form="newtoken">
              Create token
            </button>
          </>
        }
      >
        <form id="newtoken" className="modal-body stack" onSubmit={create}>
          <div className="field">
            <label htmlFor="tname">Name</label>
            <input id="tname" className="input" placeholder="Claude Code on build-01" value={name} onChange={(e) => setName(e.target.value)} autoFocus />
          </div>
          <div className="field">
            <label htmlFor="tdays">Expires</label>
            <select id="tdays" className="select" value={days} onChange={(e) => setDays(e.target.value)}>
              <option value="7">In 7 days</option>
              <option value="30">In 30 days</option>
              <option value="90">In 90 days</option>
              <option value="365">In a year</option>
              <option value="0">Never</option>
            </select>
          </div>
        </form>
      </Modal>

      <Modal
        open={!!secret}
        onClose={() => setSecret(null)}
        title="Copy your token"
        description="This is the only time it will be shown. Store it somewhere safe."
        footer={
          <button className="btn btn-primary" onClick={() => setSecret(null)}>
            Done
          </button>
        }
      >
        <div className="modal-body stack">
          <Snippet code={secret ?? ""} />
          <Snippet label="Claude Code" code={`claude mcp add --transport http vitrine ${mcp} \\\n  --header "${auth}"`} />
          <Snippet label="JSON config (Cursor, .mcp.json)" code={json} />
          <Snippet label="Check it from the server" code={check} />
        </div>
      </Modal>
    </>
  );
}

function TokenTable({ tokens, loading, onRevoke, empty, apps }: { tokens: Token[]; loading: boolean; onRevoke: (t: Token) => void; empty: string; apps?: boolean }) {
  if (loading) return <div className="skeleton" style={{ height: 80, borderRadius: 14 }} />;
  if (!tokens.length) return <div className="empty-inline small">{empty}</div>;
  return (
    <div className="table-wrap">
      <table className="table">
        <thead>
          <tr>
            <th>{apps ? "App" : "Name"}</th>
            <th>Last used</th>
            <th>{apps ? "Connected" : "Expires"}</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {tokens.map((t) => (
            <tr key={t.id}>
              <td>
                <div className="token-name">
                  <span>{apps ? t.client_name || t.name : t.name}</span>
                  {!apps && <span className="mono faint">{t.prefix}…</span>}
                </div>
              </td>
              <td className="muted">{relativeTime(t.last_used_at)}</td>
              <td className="muted">{apps ? relativeTime(t.created_at) : t.expires_at ? formatDate(t.expires_at) : "Never"}</td>
              <td style={{ textAlign: "right" }}>
                <button className="btn btn-danger-ghost btn-sm" onClick={() => onRevoke(t)}>
                  <Trash /> {apps ? "Disconnect" : "Revoke"}
                </button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function Snippet({ code, label }: { code: string; label?: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <div className="snippet">
      {label && <div className="snippet-label">{label}</div>}
      <div className="codeblock">
        <pre>{code}</pre>
        <button
          className="btn btn-ghost btn-icon btn-sm"
          aria-label="Copy"
          onClick={async () => {
            await copyText(code);
            setCopied(true);
            setTimeout(() => setCopied(false), 1500);
          }}
        >
          {copied ? <Check /> : <Copy />}
        </button>
      </div>
    </div>
  );
}

type Client = "claude-code" | "claude" | "cursor" | "other";

function Connect() {
  const { instance } = useInstance();
  const [client, setClient] = useState<Client>("claude-code");
  const [creating, setCreating] = useState(false);
  const mcp = useMcpUrl();
  const cursorJson = JSON.stringify({ mcpServers: { vitrine: { url: mcp } } }, null, 2);
  const vscodeJson = JSON.stringify({ servers: { vitrine: { type: "http", url: mcp } } }, null, 2);

  return (
    <>
      <div className="connect-hero">
        <div className="connect-hero-icon">
          <Plug />
        </div>
        <div>
          <h2>Give your AI a place to publish</h2>
          <p className="muted">
            Vitrine speaks the Model Context Protocol. Once connected, your assistant can publish pages, iterate on new versions, read comments and use stored data, all as you.
          </p>
        </div>
      </div>

      <Section title="Server URL" desc="Works with any MCP client that supports remote HTTP servers.">
        <Snippet code={mcp} />
      </Section>

      <Section title="Set up your client" desc="Sign-in uses your Vitrine account through OAuth. Use a token only for clients that need a static header.">
        <div className="stack">
          <Segmented
            value={client}
            onChange={setClient}
            options={[
              { value: "claude-code", label: "Claude Code" },
              { value: "claude", label: "Claude Desktop & claude.ai" },
              { value: "cursor", label: "Cursor / VS Code" },
              { value: "other", label: "Other" },
            ]}
          />
          {client === "claude-code" && (
            <div className="stack">
              <Snippet label="Add the server, then run /mcp in Claude Code to sign in" code={`claude mcp add --transport http vitrine ${mcp}`} />
            </div>
          )}
          {client === "claude" && (
            <ol className="steps">
              <li>
                Open <b>Settings → Connectors</b> and choose <b>Add custom connector</b>.
              </li>
              <li>
                Name it <b>{instance.name || "Vitrine"}</b> and paste the server URL:
                <Snippet code={mcp} />
              </li>
              <li>Click Connect and approve access with your company account.</li>
            </ol>
          )}
          {client === "cursor" && (
            <div className="stack">
              <Snippet label="Cursor · ~/.cursor/mcp.json" code={cursorJson} />
              <Snippet label="VS Code · .vscode/mcp.json" code={vscodeJson} />
            </div>
          )}
          {client === "other" && (
            <p className="muted">
              Point your client to the server URL above using the Streamable HTTP transport. If it supports OAuth, it discovers sign-in automatically; otherwise send{" "}
              <code>Authorization: Bearer &lt;token&gt;</code> with a personal access token (see below).
            </p>
          )}
        </div>
      </Section>

      <Section title="Server without a browser" desc="OAuth sign-in needs a browser. On a headless server, in CI or in a container, use a long-lived personal access token sent as a header.">
        <div>
          <button className="btn btn-secondary" onClick={() => setCreating(true)}>
            <KeyRound /> Create a token
          </button>
        </div>
      </Section>
      <NewToken open={creating} onClose={() => setCreating(false)} defaultName="Headless server" defaultDays="365" />

      <Section title="Agent skill" desc="Teaches Claude Code and compatible agents how to design great artifacts and use Vitrine well.">
        <div className="stack">
          <div>
            <a className="btn btn-secondary" href="/api/skill.zip" download="vitrine-skill.zip">
              <Download /> Download skill
            </a>
          </div>
          <Snippet label="Install for Claude Code" code="unzip vitrine-skill.zip -d ~/.claude/skills/" />
        </div>
      </Section>

      <Section title="Try it" desc="Once connected, ask something like:">
        <div className="prompt-examples">
          <p>“Turn this CSV into an interactive dashboard and publish it to Vitrine.”</p>
          <p>“Write a one-page brief of our onboarding process as a Vitrine artifact, share it with the people-ops group.”</p>
          <p>“Read the comments on my roadmap artifact and publish a new version that addresses them.”</p>
        </div>
      </Section>
    </>
  );
}

const REPO = "https://github.com/qjoly/vitrine";

function About() {
  const { instance } = useInstance();
  const toast = useToast();
  const release = /^\d+\.\d+\.\d+/.test(instance.version) ? instance.version : "";
  const sha = instance.revision || "";
  const short = sha.slice(0, 7);
  const text = `Vitrine ${instance.version || "unknown"}${short ? ` (${short})` : ""}`;
  return (
    <Section title="Version" desc="The Vitrine build this instance runs. Include it when you report a problem.">
      <div className="stack">
        <div className="about-version">
          <strong>Vitrine {instance.version || "unknown"}</strong>
          {short && (
            <a className="mono faint" href={`${REPO}/commit/${sha}`} target="_blank" rel="noreferrer">
              commit {short}
            </a>
          )}
        </div>
        <div className="row">
          <button className="btn btn-secondary" onClick={() => copyText(text).then(() => toast.success("Version copied"))}>
            <Copy /> Copy
          </button>
          <a className="btn btn-secondary" href={release ? `${REPO}/releases/tag/v${release}` : `${REPO}/releases`} target="_blank" rel="noreferrer">
            <ExternalLink /> {release ? "Release notes" : "Releases"}
          </a>
        </div>
      </div>
    </Section>
  );
}
