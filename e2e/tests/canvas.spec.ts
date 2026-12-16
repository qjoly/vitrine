import fs from "node:fs";
import { expect, page as html, test, type Artifact } from "../fixtures";

test("a canvas runs its pages side by side, and every viewer feature reaches them", async ({ page, api }) => {
  const checkout = {
    nodes: [
      { id: "g1", type: "group", label: "Payment", x: 0, y: 0, width: 1800, height: 900 },
      { id: "t1", type: "text", text: "# Payment step", x: 40, y: 20, width: 800, height: 90 },
      { id: "phone", type: "file", file: "screens/phone.html", x: 40, y: 180, width: 390, height: 600 },
      { id: "desk", type: "file", file: "screens/desktop.html", x: 520, y: 180, width: 1200, height: 600 },
    ],
    edges: [{ id: "e1", fromNode: "phone", toNode: "desk", label: "same step" }],
  };
  const later = { nodes: [{ id: "n1", type: "text", text: "Nothing yet", color: "2", x: 40, y: 40, width: 300, height: 100 }] };
  // Each page reports the width it is laid out at: its own, not the viewer's.
  const screen = (name: string, title: string) =>
    html(`<p id="w"></p><h2>Pay on ${name}</h2>`, "document.getElementById('w').textContent = 'width ' + innerWidth;").replace("<title>e2e</title>", `<title>${title}</title>`);
  const r = await api.ctx.post("/api/artifacts", {
    data: {
      title: "Checkout screens",
      files: [
        { path: "1 Checkout.canvas", content: JSON.stringify(checkout) },
        { path: "2 Later.canvas", content: JSON.stringify(later) },
        { path: "screens/phone.html", content: screen("phone", "Phone") },
        { path: "screens/desktop.html", content: screen("desktop", "Desktop") },
      ],
    },
  });
  expect(r.ok()).toBeTruthy();
  const a = (await r.json()) as Artifact & { kind: string };
  expect(a.kind).toBe("canvas");

  // At 100%, so clicks land where the page is (Playwright doesn't map clicks through scaled frames).
  await page.addInitScript((id) => {
    // Init scripts run in the sandboxed pages too, which have no localStorage of their own.
    if (window === window.top) localStorage.setItem(`vitrine:canvas-view:${id}:1 Checkout.canvas`, JSON.stringify({ z: 1, tx: 0, ty: 0 }));
  }, a.id);
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto(`/a/${a.id}`);

  const phone = page.frameLocator('iframe[src*="screens/phone.html"]');
  const desk = page.frameLocator('iframe[src*="screens/desktop.html"]');
  await expect(phone.locator("#w")).toHaveText("width 390");
  await expect(desk.locator("#w")).toHaveText("width 1200");
  await expect(page.locator(".cv-strip").first()).toContainText("Phone");
  await expect(page.locator(".cv-current .cv-text h1")).toHaveText("Payment step");
  await expect(page.getByRole("tab")).toHaveText(["Checkout", "Later"]);

  // Pages are inert until clicked, then they take the pointer.
  await expect(page.locator(".cv-active")).toHaveCount(0);
  await page.locator(".cv-shield").first().click();
  await expect(page.locator(".cv-active")).toHaveCount(1);

  // Comments pin to an element of a page and come back to it from another tab.
  await page.getByRole("button", { name: "Comments", exact: true }).click();
  await page.getByRole("button", { name: "Pin to element" }).click();
  await desk.locator("h2").click();
  await expect(page.locator(".anchor-chip")).toContainText("Pay on desktop");
  await page.getByPlaceholder("Add a comment…").fill("Bigger title");
  await page.locator(".composer:not(.compact)").getByRole("button", { name: "Send" }).click();
  const thread = page.locator("article.thread").filter({ hasText: "Bigger title" });
  await expect(thread).toHaveCount(1);
  const [saved] = await api.comments(a.id);
  expect((saved.anchor as { file?: string } | null)?.file).toBe("screens/desktop.html");
  await page.getByRole("tab", { name: "Later" }).click();
  await expect(page.locator(".cv-current .cv-text")).toContainText("Nothing yet");
  await thread.locator(".comment-anchor").click();
  await expect(page.getByRole("tab", { selected: true })).toHaveText("Checkout");
  await expect(desk.locator("[data-vitrine-overlay]")).toBeVisible();
  await page.getByRole("button", { name: "Close panel" }).click();
  await page.getByRole("button", { name: "Fit everything" }).click();

  // A page goes full screen at its own size.
  await page.getByRole("button", { name: "Show Phone full screen" }).click();
  await expect.poll(() => page.evaluate(() => document.fullscreenElement?.className ?? "")).toBe("cv-frame");
  await expect(phone.locator("#w")).toHaveText("width 390");
  await page.evaluate(() => document.exitFullscreen());
  await expect.poll(() => page.evaluate(() => !!document.fullscreenElement)).toBe(false);

  // PNG: the page in use exports itself. PDF: the viewer prints the canvas, a sheet per page.
  await page.locator(".cv-shield").last().click();
  await page.getByRole("button", { name: "More" }).click();
  const [download] = await Promise.all([page.waitForEvent("download"), page.getByRole("menuitem", { name: "Download as PNG" }).click()]);
  expect(fs.readFileSync(await download.path()).subarray(1, 4).toString()).toBe("PNG");
  await page.evaluate(() => {
    window.print = () => {
      const boards = [...document.querySelectorAll(".cv-current .cv-board")];
      document.body.dataset.printed = `${document.title}|${document.body.classList.contains("cv-printing")}|${boards.length}`;
    };
  });
  await page.getByRole("button", { name: "More" }).click();
  await page.getByRole("menuitem", { name: "Download as PDF…" }).click();
  await expect.poll(() => page.evaluate(() => document.body.dataset.printed)).toBe("Checkout screens|true|2");
  await expect(page.locator("body.cv-printing")).toHaveCount(0);

  // Visual editing reaches every page, and saves their changes together (back at 100%, see above).
  await page.reload();
  await page.getByRole("button", { name: "Edit page" }).click();
  await expect(page.locator(".editbar")).toContainText("No changes yet");
  await expect(page.locator('iframe[src*="screens/desktop.html"]')).toHaveCount(1);
  await expect(desk.locator("h2[data-vitrine-src]")).toBeAttached({ timeout: 15_000 });
  await desk.locator("h2").dblclick();
  await expect(desk.locator("h2")).toHaveAttribute("contenteditable", /.+/);
  await page.keyboard.press("ControlOrMeta+A");
  await page.keyboard.type("Pay here");
  await page.keyboard.press("Enter");
  await expect(page.locator(".editbar")).toContainText("1 change");
  await page.locator(".editbar").getByRole("button", { name: "Done" }).click();
  await page.getByRole("dialog", { name: /^Review/ }).getByRole("button", { name: "Save as new version" }).click();
  await expect.poll(async () => (await api.get(a.id)).version.number).toBe(2);
  expect(await api.file(a.id, 2, "screens/desktop.html")).toContain("<h2>Pay here</h2>");

  // In lists, a canvas shows its cover: the first page of its first tab.
  await page.goto("/");
  await expect(page.locator(".acard", { hasText: "Checkout screens" }).first().locator(".thumb iframe")).toHaveAttribute("src", /\/screens\/phone\.html$/);
  expect(errors).toEqual([]);
});
