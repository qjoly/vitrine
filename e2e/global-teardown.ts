import fs from "node:fs";
import path from "node:path";
import { readState } from "./state";

export default async function globalTeardown() {
  const s = readState();
  try {
    process.kill(s.pid, "SIGTERM");
  } catch {
    /* already gone */
  }
  for (let i = 0; i < 50 && alive(s.pid); i++) await new Promise((r) => setTimeout(r, 100));
  // Keep the server log next to the test results for failed runs.
  const results = path.join(import.meta.dirname, "test-results");
  fs.mkdirSync(results, { recursive: true });
  fs.copyFileSync(s.log, path.join(results, "server.log"));
  if (!process.env.E2E_KEEP) fs.rmSync(s.dir, { recursive: true, force: true });
}

function alive(pid: number) {
  try {
    process.kill(pid, 0);
    return true;
  } catch {
    return false;
  }
}
