// Exercise the real account panel with isolated login and quota responses.
import assert from "node:assert/strict";
import { createWorkbench } from "./workbench-fixture.mjs";

const { page, browser, state, errors } = await createWorkbench({
  url: process.env.CAGE_UI_URL || "http://127.0.0.1:5178",
});
const profile = {
  number: 2, id: "a".repeat(24), source: "managed", label: "Work", name: "work",
  browser_profile: true, desktop_instance_id: "default", desktop_status: "ready",
  status: "changed", email: "original@example.test", organization: "organization-original",
};
const next = { id: profile.id, email: "replacement@example.test", organization: "organization-new", plan: "max", identity: "b".repeat(64) };
let replacement = next;
const changes = [];
try {
  state.status.ready = state.status.vm_running = state.status.account_desktops_supported = true;
  await page.route("**/api/claude-accounts*", route => {
    const action = route.request().postDataJSON();
    if (action?.action === "preview_rebind") return route.fulfill({ json: next });
    if (action?.action === "rebind") {
      changes.push(action);
      replacement = undefined;
      Object.assign(profile, { email: next.email, organization: next.organization, plan: next.plan,
        status: "ready", desktop_status: "identity_conflict" });
    }
    if (action?.action === "refresh") changes.push(action);
    return route.fulfill({ json: { accounts: [profile], replacement, detection_status: "signed_out",
      scheduling: { mode: "balanced", switch_policy: "ask" } } });
  });
  const open = async () => {
    await page.reload();
    await page.getByRole("button", { name: "Claude 账号管理", exact: true }).click();
  };
  const dialog = page.getByRole("dialog", { name: "更换绑定账号" });
  const card = page.getByRole("article", { name: "#02 Work" });
  await open();
  await dialog.getByText(next.email).waitFor();
  await dialog.getByText(profile.email).waitFor();
  await dialog.getByText(/对话历史会发送给新账号/).waitFor();
  if (process.env.REBIND_SCREENSHOT) await page.screenshot({ path: process.env.REBIND_SCREENSHOT, animations: "disabled" });
  await page.keyboard.press("Escape");
  await dialog.waitFor({ state: "hidden" });
  assert.deepEqual(changes, []);
  await page.getByRole("button", { name: "隐藏 Claude 账号名和邮箱" }).click();
  await card.waitFor({ state: "hidden" });
  assert.ok(!(await page.locator("body").innerText()).includes("@example.test"));
  await page.getByRole("button", { name: "隐藏 Claude 账号名和邮箱" }).click();
  // A previously completed OAuth login survives controller restart without a preview.
  replacement = undefined;
  await open();
  await card.getByRole("button", { name: "更换绑定账号" }).click();
  await dialog.getByText(next.email).waitFor();
  await dialog.getByRole("button", { name: "确认更换" }).click();
  await card.getByText(/replacement@example.test/).waitFor();
  await card.getByText(/请在 Desktop 中登录当前绑定的账号/).waitFor();
  await card.getByRole("button", { name: "重新授权 Code" }).waitFor();
  assert.deepEqual(changes, [{ action: "rebind", id: profile.id, identity: next.identity }, { action: "refresh", id: profile.id }]);
  assert.deepEqual(errors, []);
  console.log("Claude rebind panel passed");
} finally {
  await browser.close();
}
