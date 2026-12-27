import { useState } from "react";
import { Copy } from "lucide-react";
import { errorMessage, type Webhook, type WebhookFormat } from "../api";
import { copyText } from "../lib/clipboard";
import { relativeTime } from "../lib/format";
import { useToast } from "../lib/toast";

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

// WebhookForm edits one webhook: a user's in Settings, or a space's. save with an empty url removes it.
export function WebhookForm({
  saved,
  save: put,
  test: send,
}: {
  saved: Webhook | null;
  save: (url: string, format: WebhookFormat) => Promise<void>;
  test: () => Promise<string>;
}) {
  const toast = useToast();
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
      await put(url.trim(), format);
      toast.success(url.trim() ? "Webhook saved" : "Webhook removed");
    });
  const test = () =>
    run(async () => {
      const status = await send();
      if (status.startsWith("2")) toast.success(`Test sent · ${status}`);
      else toast.error(`Test failed · ${status}`);
    });
  const remove = () =>
    run(async () => {
      await put("", format);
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
