import { expect, page as html, test, type Artifact } from "../fixtures";

test("a canvas shows its pages live side by side, and comments pin inside them", async ({ page, api }) => {
  const canvas = {
    nodes: [
      { id: "g1", type: "group", label: "Checkout", x: 0, y: 0, width: 1800, height: 900 },
      { id: "t1", type: "text", text: "# Payment step", x: 40, y: 20, width: 800, height: 90 },
      { id: "phone", type: "file", file: "screens/phone.html", x: 40, y: 180, width: 390, height: 600 },
      { id: "desk", type: "file", file: "screens/desktop.html", x: 520, y: 180, width: 1200, height: 600 },
      { id: "g2", type: "group", label: "Later", x: 0, y: 1400, width: 800, height: 400 },
      { id: "n1", type: "text", text: "Nothing yet", color: "2", x: 40, y: 1440, width: 300, height: 100 },
    ],
    edges: [{ id: "e1", fromNode: "phone", toNode: "desk", label: "same step" }],
  };
  // Each page reports the width it is laid out at: the frame's, not the viewer's.
  const screen = (name: string) => html(`<p id="w"></p><button id="pay">Pay on ${name}</button>`, "document.getElementById('w').textContent = 'width ' + innerWidth;");
  const r = await api.ctx.post("/api/artifacts", {
    data: {
      title: "Checkout screens",
      files: [
        { path: "index.canvas", content: JSON.stringify(canvas) },
        { path: "screens/phone.html", content: screen("phone").replace("<title>e2e</title>", "<title>Phone</title>") },
        { path: "screens/desktop.html", content: screen("desktop") },
      ],
    },
  });
  expect(r.ok()).toBeTruthy();
  const a = (await r.json()) as Artifact & { kind: string };
  expect(a.kind).toBe("canvas");

  // At 100%, so clicks land where the page is (Playwright doesn't map clicks through scaled frames).
  await page.addInitScript((id) => {
    // Init scripts run in the sandboxed pages too, which have no localStorage of their own.
    if (window === window.top) localStorage.setItem(`vitrine:canvas-view:${id}`, JSON.stringify({ z: 1, tx: 0, ty: 0 }));
  }, a.id);
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto(`/a/${a.id}`);

  const phone = page.frameLocator('iframe[src*="screens/phone.html"]');
  const desk = page.frameLocator('iframe[src*="screens/desktop.html"]');
  await expect(phone.locator("#w")).toHaveText("width 390");
  await expect(desk.locator("#w")).toHaveText("width 1200");
  await expect(page.locator(".cv-strip").first()).toContainText("Phone");
  await expect(page.locator(".cv-text h1")).toHaveText("Payment step");
  await expect(page.locator(".cv-sections button")).toHaveText(["Checkout", "Later"]);

  // Pages are inert until clicked, then they take the pointer.
  await expect(page.locator(".cv-active")).toHaveCount(0);
  await page.locator('.cv-shield[data-board="phone"]').click();
  await expect(page.locator(".cv-active")).toHaveCount(1);

  await page.getByRole("button", { name: "Comments", exact: true }).click();
  await page.getByRole("button", { name: "Pin to element" }).click();
  await desk.locator("#pay").click();
  await expect(page.locator(".anchor-chip")).toContainText("Pay on desktop");
  await page.getByPlaceholder("Add a comment…").fill("Bigger button");
  await page.locator(".composer:not(.compact)").getByRole("button", { name: "Send" }).click();
  const thread = page.locator("article.thread").filter({ hasText: "Bigger button" });
  await expect(thread).toHaveCount(1);
  const [saved] = await api.comments(a.id);
  expect((saved.anchor as { file?: string } | null)?.file).toBe("screens/desktop.html");

  // From elsewhere on the canvas, the comment brings its page back and highlights the element.
  await page.locator(".cv-sections button", { hasText: "Later" }).click();
  await thread.locator(".comment-anchor").click();
  await expect(desk.locator("[data-vitrine-overlay]")).toBeVisible();
  await expect(phone.locator("[data-vitrine-overlay]")).toBeHidden();
  expect(errors).toEqual([]);
});
