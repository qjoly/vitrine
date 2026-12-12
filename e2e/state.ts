import fs from "node:fs";

export const STATE_ENV = "VITRINE_E2E_STATE";

export type UserKey = "admin" | "bob" | "gina";

export type State = {
  baseURL: string;
  pid: number;
  dir: string;
  log: string;
  pat: string;
  ids: Record<UserKey, string>;
  users: Record<UserKey, { email: string; password: string; name: string; storage: string }>;
};

export function readState(): State {
  const file = process.env[STATE_ENV];
  if (!file) throw new Error(`${STATE_ENV} is unset: run the suite with playwright test`);
  return JSON.parse(fs.readFileSync(file, "utf8"));
}
