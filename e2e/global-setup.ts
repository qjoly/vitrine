import { execFileSync, spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import fs from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import { request } from "@playwright/test";
import { STATE_ENV, type State, type UserKey } from "./state";

const repo = path.resolve(import.meta.dirname, "..");

function freePort(): Promise<number> {
  return new Promise((resolve, reject) => {
    const srv = net.createServer();
    srv.once("error", reject);
    srv.listen(0, "127.0.0.1", () => {
      const { port } = srv.address() as net.AddressInfo;
      srv.close(() => resolve(port));
    });
  });
}

function run(cmd: string, args: string[], cwd: string) {
  execFileSync(cmd, args, { cwd, stdio: "inherit", env: { ...process.env, CGO_ENABLED: "0" } });
}

// The SPA is embedded at build time, so it is built before the binary.
function build(dir: string): string {
  if (process.env.E2E_BIN) return path.resolve(process.env.E2E_BIN);
  if (!process.env.E2E_SKIP_WEB_BUILD) {
    if (!fs.existsSync(path.join(repo, "web/node_modules"))) run("npm", ["ci", "--no-audit", "--no-fund"], path.join(repo, "web"));
    run("npm", ["run", "build"], path.join(repo, "web"));
  }
  const bin = path.join(dir, "vitrine");
  run("go", ["build", "-o", bin, "./cmd/vitrine"], repo);
  return bin;
}

async function waitHealthy(url: string, child: { exitCode: number | null }, log: string) {
  const deadline = Date.now() + 30_000;
  while (Date.now() < deadline) {
    if (child.exitCode !== null) throw new Error(`vitrine exited (${child.exitCode}):\n${fs.readFileSync(log, "utf8")}`);
    try {
      if ((await fetch(`${url}/healthz`)).ok) return;
    } catch {
      /* not listening yet */
    }
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error(`vitrine did not become healthy:\n${fs.readFileSync(log, "utf8")}`);
}

export default async function globalSetup() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "vitrine-e2e-"));
  const bin = build(dir);
  const port = await freePort();
  const baseURL = `http://127.0.0.1:${port}`;
  const log = path.join(dir, "server.log");
  const admin = { email: "admin@e2e.test", password: "admin-password-e2e", name: "Ada Admin" };

  const out = fs.openSync(log, "a");
  const child = spawn(bin, ["serve"], {
    cwd: dir,
    stdio: ["ignore", out, out],
    env: {
      ...process.env,
      VITRINE_LISTEN: `127.0.0.1:${port}`,
      VITRINE_PUBLIC_URL: baseURL,
      VITRINE_DATABASE_URL: `sqlite://${path.join(dir, "vitrine.db")}`,
      VITRINE_SECRET: randomBytes(32).toString("hex"),
      VITRINE_ADMIN_EMAIL: admin.email,
      VITRINE_ADMIN_PASSWORD: admin.password,
      VITRINE_WEBHOOKS: "false",
    },
  });
  await waitHealthy(baseURL, child, log);

  const state: State = { baseURL, pid: child.pid!, dir, log, pat: "", ids: {} as State["ids"], users: {} as State["users"] };
  const users: Record<UserKey, { email: string; password: string; name: string; role?: string }> = {
    admin,
    bob: { email: "bob@e2e.test", password: "bob-password-e2e", name: "Bob Builder", role: "member" },
    gina: { email: "gina@e2e.test", password: "gina-password-e2e", name: "Gina Guest", role: "guest" },
  };

  // One sign-in per user for the whole run: logins are rate limited per IP.
  const adminCtx = await request.newContext({ baseURL });
  await login(adminCtx, admin);
  const named = await adminCtx.patch("/api/me", { data: { name: admin.name } });
  if (!named.ok()) throw new Error(`rename admin: ${named.status()} ${await named.text()}`);
  for (const key of ["bob", "gina"] as const) {
    const u = users[key];
    const r = await adminCtx.post("/api/admin/users", { data: { email: u.email, name: u.name, password: u.password, role: u.role } });
    if (!r.ok()) throw new Error(`create ${key}: ${r.status()} ${await r.text()}`);
  }
  const tok = await adminCtx.post("/api/tokens", { data: { name: "e2e" } });
  state.pat = (await tok.json()).secret;

  for (const key of Object.keys(users) as UserKey[]) {
    const ctx = key === "admin" ? adminCtx : await request.newContext({ baseURL });
    if (key !== "admin") await login(ctx, users[key]);
    const me = await (await ctx.get("/api/me")).json();
    state.ids[key] = me.id;
    const file = path.join(dir, `${key}.json`);
    await ctx.storageState({ path: file });
    state.users[key] = { ...users[key], storage: file };
    await ctx.dispose();
  }

  const stateFile = path.join(dir, "state.json");
  fs.writeFileSync(stateFile, JSON.stringify(state, null, 2));
  process.env[STATE_ENV] = stateFile;
}

async function login(ctx: Awaited<ReturnType<typeof request.newContext>>, u: { email: string; password: string }) {
  const r = await ctx.post("/api/auth/login", { data: { email: u.email, password: u.password } });
  if (!r.ok()) throw new Error(`login ${u.email}: ${r.status()} ${await r.text()}`);
}
