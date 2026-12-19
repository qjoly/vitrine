import { expect, openViewer, page as html, stage, test } from "../fixtures";

// The page logs each delivery's docChanges() as type:id:oldIndex:newIndex:n, and which
// snapshot objects it got again unchanged (===) from the previous delivery.
const board = html(
  '<pre id="get"></pre><pre id="lease"></pre><pre id="log"></pre>',
  `(async () => {
  const db = await claude.use("db");
  const fmt = (s) => s.docChanges().map((c) => [c.type, c.doc.id, c.oldIndex, c.newIndex, c.doc.data().n].join(":")).join(",");
  document.getElementById("get").textContent = fmt(await db.collection("tasks").orderBy("n").get());
  const lock = db.doc("locks/editor");
  const a = await lock.acquire({ holder: "tab-1", ttlMs: 60000, data: { by: "tab-1" } });
  const b = await lock.acquire({ holder: "tab-2" });
  document.getElementById("lease").textContent = JSON.stringify([a.acquired, a.holder, a.version, !!a.expiresAt, b.acquired, "holder" in b, b.expiresAt === a.expiresAt]);
  const lines = [];
  let prev = [];
  db.collection("tasks").orderBy("n").onSnapshot((s) => {
    const kept = s.docs.filter((d) => prev.includes(d)).map((d) => d.id).join("|");
    prev = s.docs;
    lines.push(fmt(s) + (kept ? " kept=" + kept : ""));
    document.getElementById("log").textContent = lines.join("\\n");
  });
})();`,
);

test("query snapshots report docChanges and keep unchanged documents", async ({ page, api }) => {
  const a = await api.create("Task board", board);
  const write = (ops: object[]) => api.ctx.post(`/api/artifacts/${a.id}/db/write`, { data: { ops } }).then((r) => expect(r.ok()).toBe(true));
  await write([
    { op: "set", path: "tasks/a", data: { n: 1 } },
    { op: "set", path: "tasks/b", data: { n: 2 } },
  ]);

  await openViewer(page, a.id);
  const frame = await stage(page);
  const log = frame.locator("#log");
  await expect(frame.locator("#get")).toHaveText("added:a:-1:0:1,added:b:-1:1:2");
  await expect(frame.locator("#lease")).toHaveText('[true,"tab-1",1,true,false,false,true]');
  await expect(log).toHaveText("added:a:-1:0:1,added:b:-1:1:2");

  await write([{ op: "set", path: "tasks/c", data: { n: 0 } }]);
  await expect(log).toContainText("added:c:-1:0:0 kept=a|b");
  await write([{ op: "merge", path: "tasks/a", data: { n: 5 } }]);
  await expect(log).toContainText("modified:a:1:2:5 kept=c|b");
  // A removal carries the last body the listener saw.
  await write([{ op: "delete", path: "tasks/b" }]);
  await expect(log).toContainText("removed:b:1:-1:2 kept=c|a");
  await expect(log).toHaveText(
    ["added:a:-1:0:1,added:b:-1:1:2", "added:c:-1:0:0 kept=a|b", "modified:a:1:2:5 kept=c|b", "removed:b:1:-1:2 kept=c|a"].join("\n"),
  );
});
