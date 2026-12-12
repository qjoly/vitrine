import type { BrowserContext, Page } from "@playwright/test";
import { expect, openViewer, page as html, stage, test } from "../fixtures";

// Fake Web Speech API: recognitions and utterances are driven from the test through window.__voice.
function speechStubs() {
  const voice: { recs: unknown[]; spoken: string[]; finish: () => void } = { recs: [], spoken: [], finish: () => {} };
  (window as unknown as { __voice: typeof voice }).__voice = voice;
  class FakeRecognition {
    lang = "";
    continuous = false;
    interimResults = false;
    onstart: (() => void) | null = null;
    onresult: ((e: unknown) => void) | null = null;
    onerror: ((e: unknown) => void) | null = null;
    onend: (() => void) | null = null;
    active = false;
    constructor() {
      voice.recs.push(this);
    }
    start() {
      this.active = true;
      setTimeout(() => this.onstart?.(), 0);
    }
    stop() {
      if (!this.active) return;
      this.active = false;
      setTimeout(() => this.onend?.(), 0);
    }
    abort() {
      this.active = false;
    }
    say(text: string) {
      this.onresult?.({ resultIndex: 0, results: [{ isFinal: true, 0: { transcript: text } }] });
    }
  }
  const w = window as unknown as Record<string, unknown>;
  w.SpeechRecognition = FakeRecognition;
  w.webkitSpeechRecognition = FakeRecognition;
  let current: SpeechSynthesisUtterance | null = null;
  const synth = {
    paused: false,
    getVoices: () => [],
    speak(u: SpeechSynthesisUtterance) {
      current = u;
      voice.spoken.push(u.text);
      setTimeout(() => u.onstart?.(new Event("start") as SpeechSynthesisEvent), 0);
    },
    cancel() {
      current = null;
    },
    pause() {
      this.paused = true;
    },
    resume() {
      this.paused = false;
    },
    addEventListener() {},
    removeEventListener() {},
  };
  voice.finish = () => {
    const u = current;
    current = null;
    u?.onend?.(new Event("end") as SpeechSynthesisEvent);
  };
  Object.defineProperty(window, "speechSynthesis", { value: synth, configurable: true });
}

const voicePage = html(
  `<button id="talk">Dictate</button> <button id="read">Read aloud</button>
<p id="dstate">idle</p><p id="heard"></p><p id="tstate">idle</p><p id="line"></p><p id="result"></p>`,
  `const $ = (id) => document.getElementById(id);
let dict, tts;
Promise.all([claude.use("dictation"), claude.use("tts")]).then(([d, t]) => {
  dict = d;
  tts = t;
  d.onState((e) => ($("dstate").textContent = e.state + (e.reason ? ":" + e.reason : "")));
  d.onFinal((e) => ($("heard").textContent += e.text));
  t.onState((e) => ($("tstate").textContent = e.state + (e.reason ? ":" + e.reason : "")));
  t.onLine((e) => ($("line").textContent = String(e.line)));
  document.body.dataset.voice = String(!!d) + "," + String(!!t);
});
// start() must run in the click itself: it checks navigator.userActivation.
$("talk").onclick = () => dict.start({ language: "en-US" }).catch((e) => ($("dstate").textContent = "error:" + e.code));
$("read").onclick = () =>
  tts.speak([{ text: "First line" }, { text: "Second line" }]).then(
    () => ($("result").textContent = "done"),
    (e) => ($("result").textContent = "error:" + e.code),
  );`,
);

async function open(page: Page, context: BrowserContext, id: string) {
  await context.addInitScript(speechStubs);
  await openViewer(page, id);
  const frame = await stage(page);
  await expect(frame.locator("body")).toHaveAttribute("data-voice", "true,true");
  return frame;
}

const say = (page: Page, text: string) =>
  page.evaluate((t) => {
    const recs = (window as unknown as { __voice: { recs: { say: (t: string) => void }[] } }).__voice.recs;
    recs[recs.length - 1].say(t);
  }, text);

test("dictation asks for consent once and streams words to the page", async ({ page, context, api }) => {
  const a = await api.create("Voice notes", voicePage);
  const frame = await open(page, context, a.id);
  const pill = page.locator(".voice-pill");

  await frame.locator("#talk").click();
  const consent = page.getByRole("dialog");
  await expect(consent).toContainText("Let this page take your dictation?");
  await consent.getByRole("button", { name: "Allow" }).click();
  await expect(frame.locator("#dstate")).toHaveText("listening");
  await expect(pill).toContainText("Listening…");

  await say(page, "hello world");
  await say(page, "again");
  await expect(frame.locator("#heard")).toHaveText("hello world again");

  await pill.getByRole("button", { name: /Stop/ }).click();
  await expect(frame.locator("#dstate")).toHaveText("idle:viewer_stopped");
  await expect(pill).toHaveCount(0);

  // Consent is remembered for this artifact.
  await frame.locator("#talk").click();
  await expect(frame.locator("#dstate")).toHaveText("listening");
  await expect(consent).toHaveCount(0);
});

test("reading aloud plays lines in order and follows the viewer's pause", async ({ page, context, api }) => {
  const a = await api.create("Story", voicePage);
  const frame = await open(page, context, a.id);
  const pill = page.locator(".voice-pill");
  const finish = () => page.evaluate(() => (window as unknown as { __voice: { finish: () => void } }).__voice.finish());

  await frame.locator("#read").click();
  await expect(frame.locator("#tstate")).toHaveText("speaking");
  await expect(frame.locator("#line")).toHaveText("0");
  await expect(pill).toContainText("Reading aloud");

  await pill.getByRole("button", { name: "Pause" }).click();
  await expect(frame.locator("#tstate")).toHaveText("paused");
  await pill.getByRole("button", { name: "Resume" }).click();
  await expect(frame.locator("#tstate")).toHaveText("speaking");

  await finish();
  await expect(frame.locator("#line")).toHaveText("1");
  await finish();
  await expect(frame.locator("#result")).toHaveText("done");
  await expect(frame.locator("#tstate")).toHaveText("idle:completed");
  await expect(pill).toHaveCount(0);
  expect(await page.evaluate(() => (window as unknown as { __voice: { spoken: string[] } }).__voice.spoken)).toEqual(["First line", "Second line"]);
});
