import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { ArtifactDetail, User } from "../../api";
import { confirm } from "../../components/Confirm";
import type { PageError, PageRequest, Reply } from "./pageBridge";
import type { StageHandle } from "./Stage";

// The viewer holds the microphone and the voice (Web Speech API); the page only sends and gets words.

interface Recognition {
  lang: string;
  continuous: boolean;
  interimResults: boolean;
  start(): void;
  stop(): void;
  abort(): void;
  onstart: (() => void) | null;
  onresult: ((e: { resultIndex: number; results: ArrayLike<{ isFinal: boolean; 0: { transcript: string } }> }) => void) | null;
  onerror: ((e: { error: string }) => void) | null;
  onend: (() => void) | null;
}

type W = { SpeechRecognition?: new () => Recognition; webkitSpeechRecognition?: new () => Recognition };
const recognizer = () => (window as unknown as W).SpeechRecognition ?? (window as unknown as W).webkitSpeechRecognition;
const synth = () => ("speechSynthesis" in window ? window.speechSynthesis : null);

const VOICES = ["buttery", "airy", "glassy", "rounded"];
const LISTEN_LIMIT = 60 * 60_000;
const PAUSE_LIMIT = 5 * 60_000;

type Line = { text: string; voice: string; rate: number | null; language: string; id?: string };
export type VoiceMode = "idle" | "listening" | "speaking" | "paused";

const clampRate = (r: number | null | undefined) => (typeof r === "number" && Number.isFinite(r) ? Math.min(1.5, Math.max(0.7, r)) : 1);

// Ended readings and dictations reject with "stopped" when something stopped them, else with their reason.
const STOPS = ["stopped", "replaced", "viewer_stopped", "interrupted", "hidden", "time_limit"];
const fail = (reason: string): PageError & { reason: string } => ({
  code: STOPS.includes(reason) ? "stopped" : reason,
  message: `Ended: ${reason.replace("_", " ")}`,
  reason,
});

function pickVoice(name: string, lang: string): SpeechSynthesisVoice | null {
  const s = synth();
  if (!s || !name) return null; // none named: the viewer's default voice
  const want = (lang || navigator.language).toLowerCase().split("-")[0];
  const pool = s
    .getVoices()
    .filter((v) => v.lang.toLowerCase().startsWith(want))
    .sort((a, b) => a.name.localeCompare(b.name));
  return pool.length ? pool[Math.max(0, VOICES.indexOf(name)) % pool.length] : null;
}

function toLines(x: unknown): Line[] | null {
  if (!Array.isArray(x) || !x.length || x.length > 100) return null;
  const out: Line[] = [];
  for (const l of x as Record<string, unknown>[]) {
    const text = typeof l?.text === "string" ? l.text : "";
    if (!text.trim() || text.length > 2000) return null;
    out.push({
      text,
      voice: VOICES.includes(String(l.voice)) ? String(l.voice) : "",
      rate: typeof l.rate === "number" ? l.rate : null,
      language: typeof l.language === "string" ? l.language.slice(0, 20) : "",
      id: typeof l.id === "string" ? l.id.slice(0, 64) : undefined,
    });
  }
  return out;
}

class VoiceHost {
  // Dictation
  private rec: Recognition | null = null;
  private dState: "idle" | "starting" | "listening" | "finishing" = "idle";
  private starting: Reply[] = [];
  private stopping: Reply[] = [];
  private endReason = "";
  private restarts = 0;
  private joined = false;
  private guessing = false; // a partial guess is on screen
  private limit = 0;
  // Reading aloud
  private reading: { lines: Line[]; idx: number; groups: { end: number; reply: Reply; played: number }[] } | null = null;
  private tState: "idle" | "starting" | "speaking" | "paused" = "idle";
  private rate = 1;
  private lineStart = 0;
  private pausedAt = 0;
  private posTimer = 0;
  private pauseTimer = 0;

  constructor(
    private post: (type: string, data: Record<string, unknown>) => void,
    private onMode: (m: VoiceMode) => void,
    private consent: () => Promise<boolean>,
  ) {}

  private mode() {
    this.onMode(
      this.dState === "listening" || this.dState === "finishing" ? "listening" : this.tState === "paused" ? "paused" : this.tState !== "idle" ? "speaking" : "idle",
    );
  }

  private setDict(state: VoiceHost["dState"], reason?: string) {
    this.dState = state;
    this.post("dictation", reason ? { kind: "state", state, reason } : { kind: "state", state });
    this.mode();
  }

  async dictStart(language: string, reply: Reply) {
    const R = recognizer();
    if (!R) return reply(undefined, { code: "unavailable", message: "This browser cannot take dictation" });
    if (this.dState === "listening") return reply(null);
    this.starting.push(reply);
    if (this.dState !== "idle") return;
    if (this.tState !== "idle") this.ttsEnd("interrupted");
    this.setDict("starting");
    const ok = await this.consent();
    // A stop may have come while the viewer was asked.
    const state: string = this.dState;
    if (state !== "starting") return;
    if (!ok) return this.dictEnd("dismissed");
    const rec = new R();
    rec.lang = language || navigator.language;
    rec.continuous = true;
    rec.interimResults = true;
    rec.onstart = () => {
      if (this.rec !== rec || this.dState !== "starting") return;
      this.setDict("listening");
      this.starting.splice(0).forEach((r) => r(null));
    };
    rec.onresult = (e) => {
      let partial = "";
      for (let i = e.resultIndex; i < e.results.length; i++) {
        const r = e.results[i];
        if (!r.isFinal) {
          partial += r[0].transcript;
          continue;
        }
        const text = r[0].transcript.trim();
        if (text) {
          // A settled piece starts with the space that joins it to the previous one.
          this.post("dictation", { kind: "final", text: (this.joined ? " " : "") + text });
          this.joined = true;
        }
        this.clearGuess();
      }
      if (partial.trim()) {
        this.guessing = true;
        this.post("dictation", { kind: "partial", text: partial.trim() });
      }
    };
    rec.onerror = (e) => {
      if (e.error === "no-speech") return;
      const map: Record<string, string> = {
        "not-allowed": "not_granted",
        "service-not-allowed": "not_granted",
        "language-not-supported": "unavailable",
        aborted: this.endReason || "stopped",
      };
      this.endReason ||= map[e.error] ?? "upstream_error";
    };
    rec.onend = () => {
      if (this.rec !== rec) return;
      // Browsers end a session after a silence: keep listening until asked to stop.
      if (this.dState === "listening" && !this.endReason && this.restarts++ < 100) {
        try {
          return rec.start();
        } catch {
          /* fall through */
        }
      }
      this.dictEnd(this.endReason || "stopped");
    };
    this.rec = rec;
    this.endReason = "";
    this.restarts = 0;
    clearTimeout(this.limit);
    this.limit = window.setTimeout(() => this.dictStop("time_limit"), LISTEN_LIMIT);
    try {
      rec.start();
    } catch {
      this.dictEnd("upstream_error");
    }
  }

  dictStop(reason: string, reply?: Reply) {
    if (this.dState === "idle") return reply?.(null);
    if (reply) this.stopping.push(reply);
    this.endReason = reason;
    if (this.rec && this.dState === "listening") {
      this.setDict("finishing");
      this.rec.stop(); // the last words arrive before onend
    } else if (this.dState === "starting") this.dictEnd(reason);
  }

  private dictEnd(reason: string) {
    const rec = this.rec;
    this.rec = null;
    clearTimeout(this.limit);
    if (rec) {
      rec.onstart = rec.onresult = rec.onerror = rec.onend = null;
      try {
        rec.abort();
      } catch {
        /* already ended */
      }
    }
    this.clearGuess();
    this.starting.splice(0).forEach((r) => r(undefined, fail(reason)));
    this.setDict("idle", reason);
    this.stopping.splice(0).forEach((r) => r(null));
  }

  private clearGuess() {
    if (!this.guessing) return;
    this.guessing = false;
    this.post("dictation", { kind: "partial", text: "" });
  }

  private setTts(state: VoiceHost["tState"], reason?: string) {
    this.tState = state;
    this.post("tts", reason ? { kind: "state", state, reason } : { kind: "state", state });
    this.mode();
  }

  speak(lines: Line[], append: boolean, reply: Reply) {
    if (!synth()) return reply(undefined, { code: "unavailable", message: "This browser cannot read aloud" });
    if (this.dState !== "idle") return reply(undefined, { code: "busy", message: "The viewer is dictating" });
    if (!append || !this.reading) {
      if (this.reading) this.ttsEnd("replaced");
      this.reading = { lines: [], idx: 0, groups: [] };
      this.setTts("starting");
    }
    const r = this.reading;
    if (r.lines.length - r.idx + lines.length > 100) return reply(undefined, { code: "rate_limited", message: "At most 100 lines may be waiting" });
    const idle = r.idx >= r.lines.length;
    r.lines.push(...lines);
    r.groups.push({ end: r.lines.length, reply, played: 0 });
    if (idle) this.next();
  }

  private next() {
    const r = this.reading;
    const s = synth();
    if (!r || !s) return;
    if (r.idx >= r.lines.length) return this.ttsEnd("completed");
    const i = r.idx;
    const l = r.lines[i];
    const u = new SpeechSynthesisUtterance(l.text);
    if (l.language) u.lang = l.language;
    const v = pickVoice(l.voice, l.language);
    if (v) u.voice = v;
    u.rate = clampRate(l.rate ?? this.rate);
    u.onstart = () => {
      if (this.reading !== r) return;
      this.lineStart = Date.now();
      if (this.tState === "starting") this.setTts("speaking");
      this.post("tts", { kind: "line", line: i, id: l.id });
      this.post("tts", { kind: "position", ms: 0, line: i, id: l.id });
      clearInterval(this.posTimer);
      this.posTimer = window.setInterval(() => {
        if (this.tState === "speaking") this.post("tts", { kind: "position", ms: Date.now() - this.lineStart, line: i, id: l.id });
      }, 200);
    };
    u.onend = () => {
      if (this.reading !== r) return;
      clearInterval(this.posTimer);
      const g = r.groups.find((g) => i < g.end);
      if (g) g.played += Date.now() - this.lineStart;
      r.idx++;
      while (r.groups.length && r.groups[0].end <= r.idx) {
        const done = r.groups.shift()!;
        done.reply({ playedMs: done.played });
      }
      this.next();
    };
    u.onerror = (e) => {
      if (this.reading !== r || e.error === "interrupted" || e.error === "canceled") return;
      this.ttsEnd(e.error === "not-allowed" ? "not_granted" : "upstream_error");
    };
    s.speak(u);
  }

  ttsEnd(reason: string) {
    const r = this.reading;
    if (!r) return;
    this.reading = null;
    clearInterval(this.posTimer);
    clearTimeout(this.pauseTimer);
    synth()?.cancel();
    r.groups.splice(0).forEach((g) => g.reply(undefined, fail(reason)));
    this.setTts("idle", reason);
  }

  pause() {
    if (!this.reading || this.tState === "paused") return;
    synth()?.pause();
    this.pausedAt = Date.now();
    this.setTts("paused");
    this.pauseTimer = window.setTimeout(() => this.ttsEnd("time_limit"), PAUSE_LIMIT);
  }

  resume() {
    if (!this.reading || this.tState !== "paused") return;
    clearTimeout(this.pauseTimer);
    this.lineStart += Date.now() - this.pausedAt;
    synth()?.resume();
    this.setTts("speaking");
  }

  handle(d: PageRequest, reply: Reply): boolean {
    switch (d.type) {
      case "dictation:start":
        void this.dictStart(typeof d.language === "string" ? d.language : "", reply);
        return true;
      case "dictation:stop":
        this.dictStop("stopped", reply);
        return true;
      case "tts:speak": {
        const lines = toLines(d.lines);
        if (!lines) reply(undefined, { code: "invalid_argument", message: "Pass 1 to 100 lines of 1 to 2,000 characters" });
        else this.speak(lines, d.append === true, reply);
        return true;
      }
      case "tts:stop":
        this.ttsEnd("stopped");
        reply(null);
        return true;
      case "tts:pause":
        this.pause();
        reply(null);
        return true;
      case "tts:resume":
        this.resume();
        reply(null);
        return true;
      case "tts:rate":
        this.rate = clampRate(d.rate as number | null);
        reply(null);
        return true;
      case "tts:languages":
        reply([...new Set((synth()?.getVoices() ?? []).map((v) => v.lang.split(/[-_]/)[0].toLowerCase()))]);
        return true;
    }
    return false;
  }

  // The viewer's own Stop, or the page going away.
  stopAll(reason: string) {
    this.dictStop(reason);
    this.ttsEnd(reason);
  }
}

// useVoice offers pages dictation and reading aloud through the viewer, for signed-in viewers.
export function useVoice(o: { stage: React.RefObject<StageHandle | null>; artifact: ArtifactDetail | null; user: User | null; url: string | null }) {
  const [mode, setMode] = useState<VoiceMode>("idle");
  const cur = useRef(o);
  cur.current = o;

  const ask = useCallback(async () => {
    const a = cur.current.artifact;
    if (!a) return false;
    const key = `vitrine:dictation-consent:${a.id}`;
    if (localStorage.getItem(key) === "1") return true;
    const ok = await confirm({
      title: "Let this page take your dictation?",
      message: `“${a.title || "This artifact"}” wants to turn what you say into text. Your browser listens; the page only gets the words.`,
      confirmLabel: "Allow",
    });
    if (ok) localStorage.setItem(key, "1");
    return ok;
  }, []);

  const voice = useMemo(() => new VoiceHost((type, data) => cur.current.stage.current?.post(type, data), setMode, ask), [ask]);

  useEffect(() => () => voice.stopAll("hidden"), [voice, o.url]);
  useEffect(() => {
    const onHide = () => document.visibilityState === "hidden" && voice.stopAll("hidden");
    document.addEventListener("visibilitychange", onHide);
    return () => document.removeEventListener("visibilitychange", onHide);
  }, [voice]);

  const host = useMemo(() => ({ dictation: !!o.user && !!recognizer(), tts: !!o.user && !!synth() }), [o.user]);

  const actions = useMemo(
    () => ({
      handle: (d: PageRequest, reply: Reply) => voice.handle(d, reply),
      stop: () => voice.stopAll("viewer_stopped"),
      pause: () => voice.pause(),
      resume: () => voice.resume(),
    }),
    [voice],
  );
  return { host, mode, ...actions };
}
