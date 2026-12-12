import { expect, openViewer, page as html, stage, test } from "../fixtures";

const counter = html(
  '<button id="vote">Vote</button> <output id="votes">…</output>',
  `const s = window.vitrine.storage;
const show = (v) => (document.getElementById("votes").textContent = String(v ?? 0));
s.get("votes", { shared: true }).then(show);
s.subscribe((e) => e.key === "votes" && show(e.value));
document.getElementById("vote").onclick = async () => {
  const n = ((await s.get("votes", { shared: true })) ?? 0) + 1;
  await s.set("votes", n, { shared: true });
  show(n);
};`,
);

test("shared page storage updates live for every viewer", async ({ page, api, pageAs, state }) => {
  const a = await api.create("Team poll", counter);
  await api.share(a.id, state.users.bob.email, "viewer");

  await openViewer(page, a.id);
  const bob = await pageAs("bob");
  await openViewer(bob, a.id);
  const mine = await stage(page);
  const his = await stage(bob);
  await expect(mine.locator("#votes")).toHaveText("0");
  await expect(his.locator("#votes")).toHaveText("0");

  await mine.locator("#vote").click();
  await expect(mine.locator("#votes")).toHaveText("1");
  await expect(his.locator("#votes")).toHaveText("1");

  // Viewers may write shared keys (polls, retros).
  await his.locator("#vote").click();
  await expect(mine.locator("#votes")).toHaveText("2");

  await page.getByRole("button", { name: "Stored data" }).click();
  const row = page.locator(".kv").filter({ hasText: "votes" });
  await expect(row.locator(".kv-preview")).toHaveText("2");
  await row.locator(".kv-row").click();
  await expect(row.locator(".kv-detail")).toContainText("Shared · updated by Bob Builder");

  await bob.reload();
  await expect((await stage(bob)).locator("#votes")).toHaveText("2");
});
