import { test as base, expect, type APIRequestContext, type BrowserContext, type FrameLocator, type Page } from "@playwright/test";
import { readState, type State, type UserKey } from "./state";

export { expect };

export type Artifact = { id: string; title: string; version: { id: string; number: number } };

type Fixtures = {
  state: State;
  api: Api;
  // Opens a page signed in as another user, in its own browser context.
  pageAs: (user: UserKey, init?: (ctx: BrowserContext) => Promise<unknown>) => Promise<Page>;
};

export const test = base.extend<Fixtures>({
  state: async ({}, use) => use(readState()),
  baseURL: async ({ state }, use) => use(state.baseURL),
  storageState: async ({ state }, use) => use(state.users.admin.storage),
  api: async ({ playwright, state }, use) => {
    const ctx = await playwright.request.newContext({ baseURL: state.baseURL, extraHTTPHeaders: { Authorization: `Bearer ${state.pat}` } });
    await use(new Api(ctx));
    await ctx.dispose();
  },
  pageAs: async ({ browser, state }, use) => {
    const opened: BrowserContext[] = [];
    await use(async (user, init) => {
      const ctx = await browser.newContext({ baseURL: state.baseURL, storageState: state.users[user].storage, viewport: { width: 1440, height: 900 } });
      opened.push(ctx);
      await init?.(ctx);
      return ctx.newPage();
    });
    await Promise.all(opened.map((c) => c.close()));
  },
});

// Api publishes and reads artifacts with the admin's personal access token.
export class Api {
  constructor(readonly ctx: APIRequestContext) {}

  private async json<T>(p: Promise<import("@playwright/test").APIResponse>): Promise<T> {
    const r = await p;
    if (!r.ok()) throw new Error(`${r.url()}: ${r.status()} ${await r.text()}`);
    return r.status() === 204 ? (undefined as T) : r.json();
  }

  create(title: string, html: string, opts: { visibility?: string; message?: string } = {}) {
    return this.json<Artifact>(
      this.ctx.post("/api/artifacts", {
        data: { title, visibility: opts.visibility ?? "private", message: opts.message ?? "First draft", files: [{ path: "index.html", content: html }] },
      }),
    );
  }

  async publish(id: string, html: string, message: string) {
    const base = (await this.get(id)).version.id;
    return this.json<{ artifact: Artifact; version: { number: number } }>(
      this.ctx.post(`/api/artifacts/${id}/versions`, {
        data: { base_version: base, files: [{ path: "index.html", content: html }], mode: "patch", message },
      }),
    );
  }

  share(id: string, email: string, role: "viewer" | "editor") {
    return this.json(this.ctx.post(`/api/artifacts/${id}/shares`, { data: { type: "user", principal: email, role } }));
  }

  get(id: string) {
    return this.json<Artifact & Record<string, unknown>>(this.ctx.get(`/api/artifacts/${id}`));
  }

  versions(id: string) {
    return this.json<{ number: number; message: string; via: string; client?: string }[]>(this.ctx.get(`/api/artifacts/${id}/versions`));
  }

  file(id: string, n: number, path = "index.html") {
    return this.ctx.get(`/api/artifacts/${id}/versions/${n}/files/${path}`).then((r) => r.text());
  }

  comments(id: string) {
    return this.json<{ body: string; anchor?: { selector: string; text: string } }[]>(this.ctx.get(`/api/artifacts/${id}/comments`));
  }
}

// page wraps a body in a minimal HTML document.
export const page = (body: string, script = "") =>
  `<!doctype html><html><head><meta charset="utf-8"><title>e2e</title></head><body>${body}${script ? `<script>${script}</script>` : ""}</body></html>`;

// stage returns the artifact frame on screen: the stage stacks frames while it crossfades between versions.
export async function stage(p: Page): Promise<FrameLocator> {
  const src = await p
    .waitForFunction(() => {
      const fs = [...document.querySelectorAll<HTMLIFrameElement>("iframe.stage-frame.loaded")];
      fs.sort((a, b) => Number(b.style.zIndex) - Number(a.style.zIndex));
      return fs[0]?.getAttribute("src") ?? null;
    })
    .then((h) => h.jsonValue());
  return p.frameLocator(`iframe.stage-frame[src=${JSON.stringify(src)}]`);
}

export async function expectStage(p: Page, text: string | RegExp) {
  await expect(async () => {
    await expect((await stage(p)).locator("body")).toContainText(text, { timeout: 1_000 });
  }).toPass({ timeout: 15_000 });
}

export async function openViewer(p: Page, id: string, query = "") {
  await p.goto(`/a/${id}${query}`);
  await expect(p.locator("iframe.stage-frame.loaded").first()).toBeAttached();
}

export const toast = (p: Page, text: string | RegExp) => p.locator(".toasts .toast").filter({ hasText: text });
