import type { Page } from "@playwright/test";
import { expect, expectStage, openViewer, test, toast } from "../fixtures";

// The editor's text without the peers' caret labels.
const doc = (p: Page) =>
  p.locator(".cm-content").evaluate((el) => {
    const c = el.cloneNode(true) as HTMLElement;
    c.querySelectorAll(".cm-peer-caret, .cm-widgetBuffer").forEach((n) => n.remove());
    return [...c.querySelectorAll(".cm-line")].map((l) => l.textContent).join("\n");
  });

test("two editors co-edit the code live and save a version", async ({ page, api, pageAs, state }) => {
  const a = await api.create("Launch notes", "<!doctype html>\n<h1>Original heading</h1>\n<p>Body</p>\n");
  await api.share(a.id, state.users.bob.email, "editor");

  await openViewer(page, a.id, "?panel=code");
  const bob = await pageAs("bob");
  await openViewer(bob, a.id, "?panel=code");
  for (const p of [page, bob]) await expect(p.locator(".code-live-who")).toContainText("Live · 2 editing");

  const mine = page.locator(".cm-content");
  const his = bob.locator(".cm-content");
  await mine.locator(".cm-line", { hasText: "Original heading" }).click();
  await page.keyboard.press("End");
  for (let i = 0; i < "</h1>".length; i++) await page.keyboard.press("ArrowLeft");
  await page.keyboard.type(" for Friday");

  // Both editors converge on the same text.
  await expect(his).toContainText("Original heading for Friday");
  await expect.poll(async () => (await doc(bob)) === (await doc(page))).toBe(true);

  // Peers see each other's carets.
  await expect(bob.locator(".cm-peer-caret")).toContainText("Ada Admin");
  await his.locator(".cm-line", { hasText: "doctype" }).click();
  await bob.keyboard.press("ControlOrMeta+End");
  for (let i = 0; i < "</p>\n".length; i++) await bob.keyboard.press("ArrowLeft");
  await bob.keyboard.type(" text");
  await expect(mine).toContainText("Body text");
  await expect(page.locator(".cm-peer-caret")).toContainText("Bob Builder");
  await expect.poll(async () => (await doc(page)) === (await doc(bob))).toBe(true);

  // Editors preview the unsaved draft.
  for (const p of [page, bob]) {
    await expect(p.locator(".code-live-status")).toHaveText("Unsaved · saves after a minute idle");
    await expectStage(p, "Original heading for Friday");
  }
  expect((await api.get(a.id)).version.number).toBe(1);

  await page.getByPlaceholder("Describe the version (optional)").fill("Plan the launch");
  await page.getByRole("button", { name: "Save version" }).click();
  await expect(toast(page, "Saved v2")).toBeVisible();
  for (const p of [page, bob]) await expect(p.locator(".code-live-status")).toHaveText("Saved as v2");

  const [v] = await api.versions(a.id);
  expect(v).toMatchObject({ number: 2, message: "Plan the launch" });
  const saved = await api.file(a.id, 2);
  expect(saved).toContain("<h1>Original heading for Friday</h1>");
  expect(saved).toContain("<p>Body text</p>");
});

// Text before a peer's caret on its line.
const beforeCaret = (p: Page) =>
  p.locator(".cm-peer-caret").evaluate((caret) => {
    const r = document.createRange();
    r.setStart(caret.closest(".cm-line")!, 0);
    r.setEndBefore(caret);
    return r.toString();
  });

// Known bug: cursors carry no document version, so a caret that arrives before the
// text it follows is shifted again by that text. Remove test.fail once fixed.
test.fail("a peer's caret stays where they typed when their edits arrive late", async ({ page, api, pageAs, state }) => {
  const head = "<!doctype html>\n<h1>Original heading for Friday".length;
  const a = await api.create("Caret drift", "<!doctype html>\n<h1>Original heading</h1>\n<p>Body</p>\n");
  await api.share(a.id, state.users.bob.email, "editor");
  await openViewer(page, a.id, "?panel=code");
  // Record the presence events Bob's page receives.
  const bob = await pageAs("bob", (ctx) =>
    ctx.addInitScript(() => {
      const w = window as unknown as { __presence: string[]; EventSource: typeof EventSource };
      const Base = w.EventSource;
      w.__presence = [];
      w.EventSource = class extends Base {
        constructor(url: string | URL, init?: EventSourceInit) {
          super(url, init);
          this.addEventListener("presence", (e) => w.__presence.push((e as MessageEvent).data));
        }
      };
    }),
  );
  await openViewer(bob, a.id, "?panel=code");
  await expect(bob.locator(".code-live-who")).toContainText("Live · 2 editing");

  // Hold Ada's edits until Bob has her final cursor, as on a slow link.
  let release!: () => void;
  const released = new Promise<void>((r) => (release = r));
  await page.context().route(/\/live\/push$/, async (route) => {
    await released;
    await route.continue();
  });
  await page.locator(".cm-line", { hasText: "Original heading" }).click();
  await page.keyboard.press("End");
  for (let i = 0; i < "</h1>".length; i++) await page.keyboard.press("ArrowLeft");
  await page.keyboard.type(" for Friday");
  await expect
    .poll(() => bob.evaluate((h) => (window as unknown as { __presence: string[] }).__presence.some((d) => d.includes(`"head":${h}`)), head))
    .toBe(true);
  release();

  await expect(bob.locator(".cm-content")).toContainText("Original heading for Friday");
  await expect.poll(() => beforeCaret(bob), { timeout: 5_000 }).toBe("<h1>Original heading for Friday");
});
