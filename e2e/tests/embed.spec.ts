import { expect, openViewer, page as html, stage, test, type Artifact } from "../fixtures";

test("a page frames its own files and other artifacts through vitrine.embedURL", async ({ page, api }) => {
  const other = await api.create("Embedded", html("<h1>Another artifact</h1>"));
  const board = html(
    '<p id="b">Board B</p>',
    "setInterval(function () { document.getElementById('b').dataset.theme = document.documentElement.dataset.theme || ''; }, 100);",
  );
  const host = html(
    '<p>Host</p><iframe id="plain" title="plain" src="boards/b.html"></iframe><iframe id="own" title="own"></iframe><iframe id="other" title="other"></iframe><iframe id="off" title="off" data-vitrine-fullscreen="off"></iframe>',
    `vitrine.embedURL("boards/b.html").then(function (u) { document.getElementById("own").src = u; });
     vitrine.embedURL({ artifact: ${JSON.stringify(other.id)} }).then(function (u) { document.getElementById("other").src = u; });
     vitrine.embedURL("boards/b.html").then(function (u) { document.getElementById("off").src = u; });`,
  );
  const r = await api.ctx.post("/api/artifacts", {
    data: { title: "Canvas", files: [{ path: "index.html", content: host }, { path: "boards/b.html", content: board }] },
  });
  expect(r.ok()).toBeTruthy();
  const a = (await r.json()) as Artifact;

  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await openViewer(page, a.id);
  const frame = await stage(page);
  await expect(frame.locator("body")).toContainText("Host");

  const own = frame.frameLocator("#own");
  await expect(own.locator("#b")).toHaveText("Board B");
  await expect(frame.frameLocator("#other").locator("h1")).toHaveText("Another artifact");
  // A plain <iframe src> of the page's own token is still refused.
  await expect(frame.frameLocator("#plain").locator("#b")).toHaveCount(0);

  // The framed page follows the host's theme.
  const theme = await frame.locator("html").getAttribute("data-theme");
  expect(theme).toMatch(/^(light|dark)$/);
  await expect(own.locator("#b")).toHaveAttribute("data-theme", theme!);

  // Each embed gets a full-screen button above it, unless it opts out.
  const full = frame.getByRole("button", { name: "Full screen", exact: true });
  await expect(full).toHaveCount(2);
  await full.first().click();
  await expect(frame.locator("#own:popover-open")).toHaveCount(1);
  await expect.poll(() => page.evaluate(() => document.fullscreenElement?.className ?? "")).toBe("stage");
  await expect(own.locator("#b")).toHaveText("Board B");
  await frame.getByRole("button", { name: "Exit full screen" }).click();
  await expect(frame.locator("#own:popover-open")).toHaveCount(0);
  await expect.poll(() => page.evaluate(() => !!document.fullscreenElement)).toBe(false);
  await expect(full).toHaveCount(2);
  await full.last().click();
  await expect(frame.locator("#other:popover-open")).toHaveCount(1);
  await page.keyboard.press("Escape");
  await expect(frame.locator("#other:popover-open")).toHaveCount(0);
  await expect.poll(() => page.evaluate(() => !!document.fullscreenElement)).toBe(false);
  expect(errors).toEqual([]);
});
