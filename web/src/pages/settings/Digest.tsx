import { useState } from "react";
import { Send } from "lucide-react";
import { api, errorMessage, type NotifyPrefs } from "../../api";
import { Switch } from "../../components/Controls";
import { useUser } from "../../lib/auth";
import { useToast } from "../../lib/toast";

// DigestSection turns the weekly digest on or off, and sends this week's one on request.
export function DigestSection({ prefs, onSaved }: { prefs: NotifyPrefs | null; onSaved: (p: NotifyPrefs) => void }) {
  const toast = useToast();
  const user = useUser();
  const [busy, setBusy] = useState(false);
  const [day, ...time] = (prefs?.digest_schedule || "Monday 08:00 UTC").split(" ");

  const setDigest = async (digest: boolean) => {
    try {
      onSaved(await api.saveNotifyPrefs({ digest }));
    } catch (e) {
      toast.error(errorMessage(e));
    }
  };
  const sendNow = async () => {
    setBusy(true);
    try {
      if (await api.sendDigest()) toast.success(`Digest sent to ${user.email}`);
      else toast.show("Nothing new this week, so there is nothing to send yet", "info");
    } catch (e) {
      toast.error(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="setting">
      <div className="setting-label">
        <h3>Weekly digest</h3>
        <p className="muted">
          {prefs && !prefs.digest_available
            ? "This instance does not send a weekly digest."
            : `Every ${day} at ${time.join(" ")}: new pages you can open, and who viewed or commented on yours.`}
        </p>
      </div>
      <div className="setting-control">
        {prefs?.digest_available && (
          <div className="row" style={{ gap: 14, flexWrap: "wrap" }}>
            <Switch checked={prefs.digest} onChange={setDigest} label="Email me the weekly digest" />
            <button className="btn btn-secondary btn-sm" onClick={sendNow} disabled={busy}>
              <Send /> Send me this week’s digest now
            </button>
          </div>
        )}
      </div>
    </section>
  );
}
