import assert from "node:assert/strict";
import { createWorkbench } from "./workbench-fixture.mjs";

const id = "b".repeat(24);
const browserInstance = {
  id, account_id: id, number: 1, label: "研发浏览器", proxy_node_id: "fixture-node",
  browser_profile: true, browser_standalone: false, browser_only: true, running: true, generation: 1,
};
const second = { ...browserInstance, browser_standalone: false, browser_only: false, number: 2, id: "c".repeat(24), account_id: "d".repeat(24), label: "个人浏览器" };
const actions = [];
let created = false;
let verificationStatus = 400;
const { page, browser, errors, state } = await createWorkbench({
  beforeNavigate: async (page, state) => {
    await page.addInitScript(id => localStorage.setItem("cage.desktop-toolbar-collapsed:" + id, "1"), second.id);
    state.status.account_desktops_supported = true;
    state.tabs = [{ id: "mail", title: "账号授权", kind: "web", emailVerification: true, url: "https://claude.ai/magic-link" }];
    state.active = "mail";
    await page.route("**/api/browser/login-status", route => {
      assert.deepEqual(route.request().postDataJSON(), { id: "mail" });
      return route.fulfill({ json: { status: verificationStatus } });
    });
    state.status.vm_running = state.status.ready = true;
    await page.route("**/api/claude-accounts*", route => route.fulfill({ json: {
      accounts: created ? [{ ...browserInstance, source: "managed", status: "signed_out", browser_instance_id: id }] : [],
      detection_status: "signed_out",
    }}));
    await page.route("**/api/claude-account-browsers", route => {
      assert.deepEqual(route.request().postDataJSON(), { label: "研发浏览器" });
      created = true;
      return route.fulfill({ json: browserInstance });
    });
    await page.route("**/api/desktop-instances/" + id + "/metadata", route => {
      assert.deepEqual(route.request().postDataJSON(), { browser: true, label: "设计" });
      browserInstance.browser_label = "设计";
      return route.fulfill({ json: browserInstance });
    });
    await page.route("**/api/claude-account-browsers/" + id, route => {
      assert.equal(route.request().method(), "DELETE");
      browserInstance.browser_profile = false;
      return route.fulfill({ json: { ok: true } });
    });
    await page.route("**/api/desktop-instances", route => {
      if (route.request().method() === "POST") {
        assert.deepEqual(route.request().postDataJSON(), { account_id: id });
        actions.push("desktop-for-owner");
        return route.fulfill({ json: browserInstance });
      }
      return route.fulfill({ json: {
        supported: true, instances: created ? [browserInstance, second] : [], accounts: [], redirects: {},
      }});
    });
    await page.route("**/api/desktop-instances/" + id + "/start", route => {
      actions.push("desktop-start");
      browserInstance.browser_only = false;
      return route.fulfill({ json: { running: false } });
    });
    await page.route("**/api/desktop-instances/" + id + "/browser*", route => {
      const action = new URL(route.request().url()).pathname.split("/").at(-1);
      if (action !== "browser" && action !== "browser-claude" && action !== "browser-resume") return route.fallback();
      actions.push(action);
      return route.fulfill({ json: { id: action, running: false } });
    });
    await page.route("**/api/desktop-instances/" + id + "/vnc-credentials",
      route => route.fulfill({ json: { native_input: false, display_scale: 1 } }));
    await page.route("**/api/desktop-instances/" + second.id + "/vnc-credentials",
      route => route.fulfill({ json: { native_input: false, display_scale: 1 } }));
    await page.route("**/api/terminals", route => {
      if (route.request().method() !== "POST") return route.fallback();
      const request = route.request().postDataJSON();
      if (request.kind === "claude") {
        assert.equal(request.claude_account_id, "login");
        state.terminals = [{ id: "project-login", title: "项目授权", workspace: request.workspace, kind: "claude-login",
          claude_account_id: id, browser_instance_id: id }];
        return route.fulfill({ json: state.terminals[0] });
      }
      if (request.claude_account_id) assert.equal(request.claude_account_id, id);
      else {
        assert.equal(request.login_proxy_node, undefined);
        created = true;
      }
      assert.equal(request.kind, "claude-login");
      assert.equal(request.background_login, true);
      state.terminals = [{ id: "fixture-login", kind: "claude-login", background_login: true, claude_account_id: id, browser_instance_id: id }];
      actions.push("code-login");
      return route.fulfill({ json: state.terminals[0] });
    });
  },
});
try {
  const accountPage = page.getByRole("main", { name: "Claude 账号管理", exact: true });
  const navigation = page.getByRole("navigation", { name: "主导航" });
  await navigation.getByRole("button", { name: "打开浏览器", exact: true }).waitFor();
  assert.equal(await navigation.getByRole("button", { name: "账号浏览器", exact: true }).count(), 0);
  await navigation.getByRole("button", { name: "新建浏览器" }).click();
  await accountPage.getByLabel("账号名称", { exact: true }).fill("研发浏览器");
  assert.equal(await accountPage.getByRole("combobox", { name: "新账号出口" }).count(), 0);
  if (process.env.CAGE_TEST_CAPTURE) await accountPage.screenshot({ path: process.env.CAGE_TEST_CAPTURE });
  assert.deepEqual(actions, []);
  await accountPage.getByRole("button", { name: "创建并打开浏览器" }).click();

  const pane = page.getByRole("region", { name: "#01 研发浏览器" });
  async function checkBrowserArea(region) {
    await region.waitFor();
    const screen = region.locator(".account-desktop-screen");
    assert.deepEqual(await screen.boundingBox(), await region.boundingBox(),
      "the browser occupies its whole pane, even during login");
    assert.equal(await region.locator("header, .desktop-toolbar-rail").count(), 0);
  }
  await checkBrowserArea(pane);
  const dropdown = navigation.getByRole("button", { name: "账号浏览器", exact: true });
  assert.equal(await dropdown.getAttribute("aria-expanded"), "true");
  const desktopToggle = navigation.getByRole("button", { name: "Claude Desktop", exact: true });
  const addDesktop = navigation.getByRole("button", { name: "新建 Desktop", exact: true });
  const addBrowser = navigation.getByRole("button", { name: "新建浏览器", exact: true });
  const centerX = async locator => {
    const box = await locator.boundingBox();
    return box.x + box.width / 2;
  };
  async function verifyHeaders() {
    const arrow = await centerX(dropdown.locator("svg").last());
    assert.equal(await centerX(desktopToggle.locator("svg").last()), arrow, "both arrows share the trailing column");
    assert.equal(await centerX(addBrowser), await centerX(addDesktop), "both plus buttons share one column");
    assert(arrow > await centerX(addBrowser) + 20);
  }
  await verifyHeaders();
  await dropdown.press("Enter");
  await desktopToggle.click();
  await verifyHeaders();
  if (process.env.SIDEBAR_CAPTURE) {
    await page.mouse.move(400, 100);
    await navigation.screenshot({ animations: "disabled", path: process.env.SIDEBAR_CAPTURE });
  }
  const viewport = page.viewportSize();
  await page.setViewportSize({ ...viewport, width: 710 });
  await verifyHeaders();
  assert(await desktopToggle.locator("span").evaluate(label => label.scrollWidth <= label.clientWidth),
    "the Desktop title fits at the narrow sidebar breakpoint");
  await page.setViewportSize(viewport);
  await desktopToggle.press("Enter");
  await verifyHeaders();
  await addDesktop.press("Enter");
  const owner = page.getByRole("combobox", { name: "Desktop 所属账号" });
  await owner.waitFor();
  const submit = page.getByRole("button", { name: "创建并打开 Desktop", exact: true });
  const before = await submit.boundingBox();
  await owner.press("Enter");
  await page.getByRole("option", { name: "在此实例中登录" }).waitFor();
  assert.deepEqual(await submit.boundingBox(), before);
  await owner.press("Escape");
  assert(await owner.evaluate(button => document.activeElement === button));
  await owner.press("Escape");
  await owner.waitFor({ state: "hidden" });
  assert(await addDesktop.evaluate(button => document.activeElement === button));
  if (await desktopToggle.getAttribute("aria-expanded") === "true") await desktopToggle.press("Enter");
  await dropdown.press("Enter");
  const first = "#01 研发浏览器";
  const trigger = name => navigation.getByRole("button", { name: name + " 的操作", exact: true });
  const menu = page.getByRole("menu", { name: first + " 的操作" });
  const browserList = navigation.locator(".browser-nav");
  const row = browserList.getByRole("button", { name: first, exact: true });
  const rowBox = await row.boundingBox();
  await row.focus();
  await trigger(first).press("Enter");
  await menu.waitFor();
  await menu.evaluate(el => Promise.all(el.getAnimations().map(animation => animation.finished)));
  assert.equal(await menu.getByRole("menuitem", { name: "查询出口 IP" }).count(), 0);
  const navBox = await navigation.locator(".browser-nav").boundingBox();
  const bounds = await menu.boundingBox();
  assert(Math.abs(navBox.x - bounds.x) < 1 && Math.abs(navBox.width - bounds.width) < 1);
  await menu.getByRole("menuitem", { name: "重命名" }).waitFor();
  await menu.getByRole("menuitem", { name: "删除实例" }).waitFor();
  if (process.env.BROWSER_MENU_CAPTURE) await page.screenshot({ animations: "disabled", path: process.env.BROWSER_MENU_CAPTURE, clip: { x: 0, y: 0, width: Math.ceil(navBox.x + navBox.width + 14), height: Math.ceil(bounds.y + bounds.height + 44) } });

  assert.deepEqual(await row.boundingBox(), rowBox);
  await page.keyboard.press("Escape");
  await menu.waitFor({ state: "hidden" });
  assert(await trigger(first).evaluate(button => document.activeElement === button));
  assert.deepEqual(await row.boundingBox(), rowBox);
  async function choose(action, name = first) {
    await browserList.getByRole("button", { name, exact: true }).hover({ position: { x: 16, y: 16 } });
    await trigger(name).click({ timeout: 4000 });
    await page.getByRole("menu", { name: name + " 的操作" }).getByRole("menuitem", { name: action, exact: true }).click({ timeout: 5000 });
  }
  await navigation.getByRole("button", { name: "Claude Desktop", exact: true }).click();
  await navigation.getByRole("button", { name: "#02 个人浏览器 · 运行中" }).press("Shift+F10");
  await navigation.getByRole("group", { name: "#02 个人浏览器 的操作" }).getByRole("button", { name: "并排打开" }).click();
  const otherPane = page.getByRole("region", { name: "#02 个人浏览器" });
  await otherPane.waitFor();
  await checkBrowserArea(pane);
  assert.equal(await otherPane.locator("header, .desktop-toolbar-rail").count(), 0);
  await choose("退出分屏", "#02 个人浏览器");
  await otherPane.waitFor({ state: "hidden" });
  await checkBrowserArea(pane);
  await choose("打开 claude.ai");
  await choose("授权 Code");
  await checkBrowserArea(pane);
  await trigger(first).click();
  await menu.waitFor();
  assert.equal(await menu.getByRole("menuitem", { name: "邮箱验证" }).count(), 0);
  await page.keyboard.press("Escape");
  await page.getByRole("navigation", { name: "主导航" }).getByRole("button", { name: "Claude 账号管理", exact: true }).click();
  await accountPage.getByRole("button", { name: "返回登录窗口" }).click();
  await checkBrowserArea(pane);
  state.terminals.push({ id: "parallel", kind: "claude-login", background_login: true,
    claude_account_id: second.account_id, browser_instance_id: second.id });
  const openMail = page.getByRole("button", { name: /^打开浏览器/ });
  await openMail.click();
  const back = page.getByRole("button", { name: "返回登录窗口" });
  await back.click({ timeout: 5000 });
  const help = page.getByRole("dialog", { name: "邮箱验证" });
  await help.getByText(/HTTP 400/).waitFor();
  await help.getByText(/邮箱验证码/).waitFor();
  await page.keyboard.press("Escape");
  await help.waitFor({ state: "hidden" });
  assert(await back.evaluate(element => document.activeElement === element));
  verificationStatus = 403;
  await back.press("Enter");
  await help.getByText(/HTTP 403/).waitFor({ timeout: 5000 });
  assert.match(await help.innerText(), /无法完成登录.*停止重试/);
  assert.equal(await help.getByRole("button", { name: "取消授权" }).count(), 0);
  await help.getByRole("button", { name: "#02 个人浏览器" }).click({ timeout: 8000 });
  await checkBrowserArea(otherPane);
  await trigger("#02 个人浏览器").click();
  const secondMenu = page.getByRole("menu", { name: "#02 个人浏览器 的操作" });
  await secondMenu.waitFor();
  assert.equal(await secondMenu.getByRole("menuitem", { name: "取消授权" }).count(), 0,
    "another browser must not cancel the active enrollment");
  await page.keyboard.press("Escape");
  assert.equal(actions.at(-1), "code-login");
  state.terminals = state.terminals.filter(t => t.id !== "parallel");
  await openMail.click();
  await back.click();
  await help.getByRole("button", { name: "#02 个人浏览器" }).waitFor({ state: "hidden", timeout: 8000 });
  await help.getByRole("button", { name: "#01 研发浏览器" }).click();
  await checkBrowserArea(pane);
  assert.equal(actions.at(-1), "code-login", "returning to email verification must not restart OAuth");
  await choose("返回 Code 授权页");
  await choose("取消授权");
  await accountPage.getByRole("button", { name: "添加账号", exact: true }).waitFor();
  assert.deepEqual(actions, ["browser", "browser-claude", "code-login", "browser-resume"]);
  await row.click();
  await checkBrowserArea(pane);
  await navigation.getByRole("button", { name: "Claude 账号管理", exact: true }).click();
  await accountPage.getByRole("button", { name: "授权 Code", exact: true }).click();
  await checkBrowserArea(pane);
  await choose("取消授权");
  await accountPage.waitFor();
  assert.equal(state.terminals.length, 0);
  await accountPage.getByRole("button", { name: "添加账号", exact: true }).waitFor();
  assert.equal(actions.at(-1), "code-login");
  // A project login is a visible terminal, separate from account enrollment.
  await page.getByRole("button", { name: /^在 .* 新建终端$/ }).first().click();
  await page.getByRole("menuitem", { name: /Claude 终端$/ }).press("Enter");
  await page.getByRole("button", { name: "创建 Claude Code 终端" }).click();
  await checkBrowserArea(pane);
  await choose("返回 Code 授权页");
  assert.equal(actions.at(-1), "browser-resume");
  state.terminals = [{ ...state.terminals[0], kind: "claude", title: "项目继续", browser_instance_id: "" }];
  await pane.waitFor({ state: "hidden" });
  await page.locator(".xterm").first().waitFor({ state: "visible" });
  assert.equal(state.tabs.some(tab => tab.incognito), false);
  await row.press("Shift+F10");
  await menu.getByRole("menuitem", { name: "重命名" }).click();
  await page.getByLabel("账号浏览器名称").fill("设计");
  await page.getByRole("button", { name: "保存名称" }).click();
  const renamed = navigation.getByRole("button", { name: "#01 设计", exact: true });
  await renamed.waitFor();
  await choose("删除实例", "#01 设计");
  const dialog = page.getByRole("dialog", { name: /删除.*设计/ });
  await dialog.getByText(/登录数据/).waitFor();
  await dialog.getByRole("button", { name: "删除实例" }).click();
  await renamed.waitFor({ state: "detached" });
  await navigation.getByRole("button", { name: "#02 个人浏览器", exact: true }).waitFor();
  await navigation.getByRole("button", { name: "Claude 账号管理", exact: true }).click();
  await accountPage.getByRole("button", { name: "打开 Desktop", exact: true }).click();
  await pane.waitFor();
  assert.deepEqual(actions.slice(-2), ["desktop-for-owner", "desktop-start"]);
  assert.deepEqual(errors, []);
} finally {
  await browser.close();
}
