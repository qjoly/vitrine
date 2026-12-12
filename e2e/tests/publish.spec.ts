import { expect, expectStage, openViewer, page as html, test } from "../fixtures";

test("an artifact published with a token shows in the sandboxed viewer", async ({ page, api, state }) => {
  const a = await api.create("REST report", html('<h1 id="t">Quarterly numbers</h1>'));

  await page.goto("/");
  await page.getByRole("link", { name: "REST report" }).first().click();
  await expect(page).toHaveURL(new RegExp(`/a/${a.id}$`));
  await expectStage(page, "Quarterly numbers");

  // Content comes from /c/<token>/ in an opaque-origin sandbox.
  const iframe = page.locator("iframe.stage-frame.loaded");
  await expect(iframe).toHaveAttribute("src", new RegExp(`^${state.baseURL}/c/[^/]+/`));
  expect(await iframe.getAttribute("sandbox")).not.toContain("allow-same-origin");
  const frame = page.frames().find((f) => f.url().includes("/c/"))!;
  expect(await frame.evaluate(() => origin)).toBe("null");
  expect(
    await frame.evaluate(() => {
      try {
        return window.parent.document.title;
      } catch {
        return "blocked";
      }
    }),
  ).toBe("blocked");
});

test("an artifact published over MCP is attributed to the client", async ({ page, api, state }) => {
  const headers = { Authorization: `Bearer ${state.pat}`, Accept: "application/json, text/event-stream" };
  const init = await api.ctx.post("/mcp", {
    headers,
    data: { jsonrpc: "2.0", id: 1, method: "initialize", params: { protocolVersion: "2025-06-18", capabilities: {}, clientInfo: { name: "claude-code", version: "1" } } },
  });
  expect(init.ok()).toBeTruthy();
  const session = init.headers()["mcp-session-id"];
  const call = await api.ctx.post("/mcp", {
    headers: { ...headers, ...(session ? { "Mcp-Session-Id": session } : {}) },
    data: {
      jsonrpc: "2.0",
      id: 2,
      method: "tools/call",
      params: { name: "publish_artifact", arguments: { title: "MCP page", content: html("<h1>Written by an agent</h1>"), message: "From MCP" } },
    },
  });
  const res = await call.json();
  expect(res.error).toBeUndefined();
  const id = res.result.structuredContent.id as string;

  const [v] = await api.versions(id);
  expect(v.via).toBe("mcp");

  await openViewer(page, id, "?panel=history");
  await expectStage(page, "Written by an agent");
  await expect(page.locator(".tl-item").first()).toContainText("From MCP");
  await expect(page.locator(".tl-item .via.ai").first()).toBeVisible();
});
