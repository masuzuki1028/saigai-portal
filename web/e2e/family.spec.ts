import { expect, expectNoSeriousA11yViolations, login, test } from "./fixtures";

// 家族共有（docs/12 7章）

const TOKEN = "A".repeat(20) + "b_-" + "9".repeat(20);

test("招待リンクを開き、ログインして家族に参加する", async ({ page }) => {
  await page.goto(`/invite?scenario=normal#${TOKEN}`);
  await expect(page.getByRole("heading", { name: "家族への招待" })).toBeVisible();
  // トークンは画面の URL に残さない
  await expect(page).not.toHaveURL(/#/);
  await expectNoSeriousA11yViolations(page);

  await page.getByRole("link", { name: "ログインして参加する" }).click();
  await page.getByRole("button", { name: /alice/ }).click();
  await expect(page.getByRole("heading", { name: "家族のグループに参加しますか？" })).toBeVisible();
  await expectNoSeriousA11yViolations(page);
  await page.getByRole("button", { name: "参加する" }).click();

  await expect(page.getByRole("heading", { name: "山田家" })).toBeVisible();
  await expect(page.getByRole("list", { name: "メンバー" })).toContainText("（あなた）");
  await expect(page.getByRole("button", { name: "招待リンクを作る" })).toHaveCount(0);
});

test("管理者が招待リンクを作り、個人の地点を家族と共有する", async ({ page }) => {
  await login(page, "family");
  await expect(page.getByRole("link", { name: /実家\s*家族/ })).toBeVisible();

  await page.getByRole("link", { name: "家族", exact: true }).click();
  await expect(page.getByRole("heading", { name: "山田家" })).toBeVisible();
  await page.getByRole("button", { name: "招待リンクを作る" }).click();
  await expect(page.getByRole("textbox", { name: /招待リンク/ })).toHaveValue(/\/invite#[A-Za-z0-9_-]{43}$/);
  await expectNoSeriousA11yViolations(page);

  await page.getByRole("link", { name: "ホームで見る" }).click();
  await page.getByRole("link", { name: /自宅/ }).click();
  page.once("dialog", (d) => void d.accept());
  await page.getByRole("button", { name: "家族と共有する" }).click();
  await expect(page.getByRole("status")).toHaveText("家族と共有しました");
  await expectNoSeriousA11yViolations(page);
});
