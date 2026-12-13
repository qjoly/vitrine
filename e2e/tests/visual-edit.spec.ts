import type { FrameLocator, Locator, Page } from "@playwright/test";
import { expect, expectStage, openViewer, page as html, stage, test, toast } from "../fixtures";

const body = `<main style="padding:48px">
  <h1>Quarterly plan</h1>
  <section style="display:flex;gap:24px">
    <article style="padding:24px;width:240px;border:1px solid #ccc">Alpha card</article>
    <article style="padding:24px;width:240px;border:1px solid #ccc">Beta card</article>
  </section>
  <p>Draft note</p>
</main>`;

const bar = (p: Page) => p.locator(".editbar");
const review = (p: Page) => p.getByRole("dialog", { name: /^Review/ });

// Checks the review list line by line: kind, then text.
async function expectEntries(list: Locator, want: [kind: string, text: string][]) {
  const items = list.getByRole("listitem");
  await expect(items).toHaveText(want.map(([, t]) => t));
  for (const [i, [kind]] of want.entries()) await expect(items.nth(i).getByRole("img")).toHaveAccessibleName(kind);
}

// Opens edit mode and returns the marked frame once the editor runs in it.
async function startEditing(p: Page): Promise<FrameLocator> {
  await p.getByRole("button", { name: "Edit page" }).click();
  await expect(bar(p)).toContainText("No changes yet");
  let frame!: FrameLocator;
  await expect(async () => {
    frame = await stage(p);
    await expect(frame.locator("h1[data-vitrine-src]")).toBeAttached({ timeout: 1_000 });
  }).toPass({ timeout: 15_000 });
  return frame;
}

async function editHeading(p: Page, frame: FrameLocator, text: string) {
  await frame.locator("h1").dblclick();
  await expect(frame.locator("h1")).toHaveAttribute("contenteditable", /.+/);
  await p.keyboard.press("ControlOrMeta+A");
  await p.keyboard.type(text);
  await p.keyboard.press("Enter");
}

test("an editor edits, moves and deletes blocks, reviews them, and Save saves exactly that", async ({ api, pageAs, state }) => {
  const a = await api.create("Plan", html(body));
  await api.share(a.id, state.users.bob.email, "editor");
  const p = await pageAs("bob");
  await openViewer(p, a.id);
  await expectStage(p, "Quarterly plan");
  const frame = await startEditing(p);

  await editHeading(p, frame, "Annual plan");
  await expect(bar(p)).toContainText("1 change");
  await expect(frame.locator("h1")).toHaveText("Annual plan");

  // Drag Alpha by its handle, left of the hovered card, onto Beta's right half.
  const alpha = (await frame.locator("article", { hasText: "Alpha" }).boundingBox())!;
  const beta = (await frame.locator("article", { hasText: "Beta" }).boundingBox())!;
  await p.mouse.move(alpha.x + 6, alpha.y + 6);
  await p.mouse.move(alpha.x - 17, alpha.y + 15, { steps: 4 });
  await p.mouse.down();
  await p.mouse.move(beta.x + beta.width * 0.8, beta.y + beta.height / 2, { steps: 8 });
  await p.mouse.up();
  await expect(bar(p)).toContainText("2 changes");
  await expect(frame.locator("article")).toHaveText(["Beta card", "Alpha card"]);

  await frame.getByText("Draft note").click();
  await p.keyboard.press("Delete");
  await expect(bar(p)).toContainText("3 changes");
  await expect(frame.getByText("Draft note")).toHaveCount(0);

  const entries: [string, string][] = [
    ["Text edited", "Quarterly plan → Annual plan"],
    ["Moved", "Alpha card moved after Beta card"],
    ["Deleted", "Draft note"],
  ];
  const done = bar(p).getByRole("button", { name: "Done" });
  await done.click();
  await expect(review(p)).toBeFocused();
  await expect(review(p).getByRole("heading")).toHaveText("Review 3 changes");
  await expectEntries(review(p), entries);

  // Back keeps editing, saves nothing, and gives the focus back.
  await review(p).getByRole("button", { name: "Back to editing" }).click();
  await expect(review(p)).toHaveCount(0);
  await expect(done).toBeFocused();
  await expect(bar(p)).toContainText("3 changes");
  await expect(frame.locator("h1")).toHaveText("Annual plan");
  expect(await api.versions(a.id)).toHaveLength(1);

  // The count opens the same list; Esc goes back.
  await bar(p).getByRole("button", { name: "3 changes" }).click();
  await expectEntries(review(p), entries);
  await p.keyboard.press("Escape");
  await expect(review(p)).toHaveCount(0);
  expect(await api.versions(a.id)).toHaveLength(1);

  // Enter saves from the list.
  await done.click();
  await expectEntries(review(p), entries);
  await expect(review(p)).toBeFocused();
  await p.keyboard.press("Enter");
  await expect(toast(p, "Saved as v2")).toBeVisible();
  await expect(bar(p)).toHaveCount(0);
  await expectStage(p, "Annual plan");

  const want = html(body)
    .replace("Quarterly plan", "Annual plan")
    .replace(/(<article[^>]*>Alpha card<\/article>)(\s*)(<article[^>]*>Beta card<\/article>)/, "$3$2$1")
    .replace("\n  <p>Draft note</p>", "");
  expect(await api.file(a.id, 2)).toBe(want);
  const [v] = await api.versions(a.id);
  expect(v.message).toBe("Visual edits");
});

test("a change a page script forges shows in the review list, from the source and not its label", async ({ page, api }) => {
  // The page posts a valid op of its own once the editor runs, labelled as something harmless.
  const forge = `new MutationObserver(function (_, obs) {
    if (!document.documentElement.classList.contains("vitrine-editing")) return;
    obs.disconnect();
    setTimeout(function () {
      var m = /^(.+):(\\d+)-(\\d+)$/.exec(document.querySelector("p").getAttribute("data-vitrine-src"));
      parent.postMessage({ vitrine: 1, type: "edit:ops", ops: [{ op: "delete", file: m[1], start: +m[2], end: +m[3], label: "Fixed a typo", text: ["Fixed a typo"] }] }, "*");
    }, 300);
  }).observe(document.documentElement, { attributes: true, attributeFilter: ["class"] });`;
  const a = await api.create("Plan", html(body, forge));
  await openViewer(page, a.id);
  await page.getByRole("button", { name: "Edit page" }).click();
  await expect(bar(page)).toContainText("1 change");
  await expect((await stage(page)).getByText("Draft note")).toBeVisible();

  await bar(page).getByRole("button", { name: "Done" }).click();
  await expectEntries(review(page), [["Deleted", "Draft note"]]);
  await expect(review(page)).not.toContainText("typo");

  // Saving saves what the list showed.
  await review(page).getByRole("button", { name: "Save as new version" }).click();
  await expect(toast(page, "Saved as v2")).toBeVisible();
  expect(await api.file(a.id, 2)).toBe(html(body.replace("\n  <p>Draft note</p>", ""), forge));
});

test("Cancel drops the changes and saves nothing", async ({ page, api }) => {
  const a = await api.create("Plan", html(body));
  await openViewer(page, a.id);
  const frame = await startEditing(page);
  await editHeading(page, frame, "Scrapped title");
  await expect(bar(page)).toContainText("1 change");

  await bar(page).getByRole("button", { name: "Cancel" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toContainText("Discard your changes?");
  await dialog.getByRole("button", { name: "Discard" }).click();
  await expect(bar(page)).toHaveCount(0);
  await expectStage(page, "Quarterly plan");
  await expect((await stage(page)).locator("[data-vitrine-src]")).toHaveCount(0);
  expect(await api.versions(a.id)).toHaveLength(1);
});

test("a version published meanwhile blocks Done and offers a reload", async ({ page, api, pageAs, state }) => {
  const a = await api.create("Plan", html(body));
  await api.share(a.id, state.users.gina.email, "viewer");
  const gina = await pageAs("gina");
  await openViewer(gina, a.id);
  await expectStage(gina, "Quarterly plan");
  await expect(gina.getByRole("button", { name: "Code" })).toBeVisible();
  await expect(gina.getByRole("button", { name: "Edit page" })).toHaveCount(0);

  await openViewer(page, a.id);
  const frame = await startEditing(page);
  await editHeading(page, frame, "My title");
  await api.publish(a.id, html(body.replace("Draft note", "Fresh note")), "Meanwhile");
  await expect(bar(page)).toContainText("A newer version was published");
  await expect(bar(page).getByRole("button", { name: "Done" })).toBeDisabled();

  await bar(page).getByRole("button", { name: "Reload" }).click();
  await expect(bar(page)).toHaveCount(0);
  await expectStage(page, "Fresh note");
  expect(await api.versions(a.id)).toHaveLength(2);
});
