import { expect, expectStage, openViewer, page as html, test } from "../fixtures";

test("a guest opens a private artifact only once it is shared with them", async ({ page, api, pageAs }) => {
  const a = await api.create("Board deck", html("<h1>Board deck content</h1>"));
  const guest = await pageAs("gina");
  await guest.goto(`/a/${a.id}`);
  await expect(guest.getByText("This artifact isn’t available")).toBeVisible();

  await openViewer(page, a.id);
  await page.getByRole("button", { name: "Share" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByPlaceholder("Add people by name or email, or a group…").fill("gina");
  await dialog.getByRole("option", { name: /Gina Guest/ }).click();
  await expect(dialog.locator(".share-item").filter({ hasText: "Gina Guest" }).getByLabel("Role")).toHaveValue("viewer");
  await dialog.getByRole("button", { name: "Done" }).click();

  // Guests land on what is shared with them.
  await guest.goto("/");
  await expect(guest).toHaveURL(/\/shared$/);
  await guest.getByRole("link", { name: "Board deck" }).first().click();
  await expectStage(guest, "Board deck content");

  await guest.getByRole("button", { name: "Code" }).click();
  await expect(guest.locator(".code-ro")).toContainText("Read-only");
  await expect(guest.locator(".cm-content")).toHaveAttribute("contenteditable", "false");
});
