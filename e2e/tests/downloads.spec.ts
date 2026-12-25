import fs from "node:fs";
import { expect, openViewer, page as html, stage, test } from "../fixtures";

const CSV = "region,total\nnorth,42\n";
const downloadsPage = html(
  `<button id="csv">CSV</button> <button id="exe">EXE</button><p id="avail"></p><p id="out"></p>`,
  `const $ = (id) => document.getElementById(id);
let dl;
claude.use("downloads").then((d) => { dl = d; $("avail").textContent = String(!!d); });
const save = (filename, data) =>
  dl.save({ filename, data }).then((r) => ($("out").textContent = r.status), (e) => ($("out").textContent = "error:" + e.code));
$("csv").onclick = () => save("Q4 \\u202Ereport.csv", ${JSON.stringify(CSV)});
$("exe").onclick = () => save("tool.exe", "MZ");`,
);

test("a page offers a file: the viewer confirms its final name, then saves it", async ({ page, api }) => {
  const a = await api.create("Downloads", downloadsPage);
  await openViewer(page, a.id);
  const frame = await stage(page);
  await expect(frame.locator("#avail")).toHaveText("true");
  const dialog = page.getByRole("dialog");

  // The bidi override is dropped from the name the visitor sees and gets.
  await frame.locator("#csv").click();
  await expect(dialog).toContainText("Save a file from this page?");
  await expect(dialog).toContainText("“Q4 report.csv” (22 B)");
  const [download] = await Promise.all([page.waitForEvent("download"), dialog.getByRole("button", { name: "Save" }).click()]);
  expect(download.suggestedFilename()).toBe("Q4 report.csv");
  expect(fs.readFileSync(await download.path(), "utf8")).toBe(CSV);
  await expect(frame.locator("#out")).toHaveText("saved");

  await frame.locator("#csv").click();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(frame.locator("#out")).toHaveText("error:declined");

  await frame.locator("#exe").click();
  await expect(frame.locator("#out")).toHaveText("error:rejected_extension");
  await expect(dialog).toHaveCount(0);
});

test("anonymous visitors get no downloads", async ({ browser, api, state }) => {
  const a = await api.create("Public downloads", downloadsPage, { visibility: "public" });
  const ctx = await browser.newContext({ baseURL: state.baseURL, storageState: { cookies: [], origins: [] } });
  const page = await ctx.newPage();
  await openViewer(page, a.id);
  await expect((await stage(page)).locator("#avail")).toHaveText("false");
  await ctx.close();
});
