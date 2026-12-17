import assert from "node:assert/strict";
import { createWorkbench } from "./workbench-fixture.mjs";
import { startDisplay } from "./rfb-wire-fixture.mjs";

const display = await startDisplay(process.env.CAGE_UI_URL || "http://127.0.0.1:5198");
const instances = ["1234567890abcdef12345678", "1234567890abcdef12345679"].map((id, i) => ({
  id, account_id: id, number: i + 1, label: "Firefox " + (i + 1), generation: 1,
  browser_profile: true, browser_standalone: true, browser_only: true, running: true,
}));
const starts = [];
const { page, browser, errors, state } = await createWorkbench({
  url: display.url, mockWebSockets: false,
  beforeNavigate: async (page, state) => {
    state.status.vm_running = state.status.ready = state.status.account_desktops_supported = true;
    await page.route("**/api/desktop-instances", route => route.fulfill({ json: {
      supported: true, instances, accounts: [], redirects: {},
    }}));
    await page.route("**/api/desktop-instances/*/browser", route => {
      starts.push(route.request().url());
      instances[0].running = true;
      instances[0].generation++;
      return route.fulfill({ json: { running: false } });
    });
    await page.route("**/api/desktop-instances/*/vnc-credentials",
      route => route.fulfill({ json: { native_input: false, display_scale: 1 } }));
  },
});
try {
  page.setDefaultTimeout(6000);
  const nav = page.getByRole("navigation", { name: "主导航" });
  const general = async () => {
    await nav.getByRole("button", { name: "#01 Firefox 1", exact: true }).press("Shift+F10");
    await page.getByRole("menuitem", { name: "默认浏览器", exact: true }).click();
  };
  const header = nav.getByRole("button", { name: "账号浏览器", exact: true });
  assert.equal((await header.innerText()).trim(), "浏览器");
  await header.click();
  async function select(i) {
    const pane = page.locator("#desktop-pane-" + instances[i].id);
    await nav.getByRole("button", { name: "#0" + (i + 1) + " " + instances[i].label, exact: true }).click();
    await pane.locator("canvas").waitFor();
    await pane.locator(".account-desktop-message").waitFor({ state: "hidden" });
    assert.equal(await page.locator(".account-desktop-pane:visible").count(), 1);
    return pane.locator("canvas").elementHandle();
  }
  const original = await select(0);
  await page.locator(".account-desktop-screen textarea").focus();
  await page.keyboard.down("ArrowLeft");
  await select(1);
  await page.keyboard.up("ArrowLeft");
  assert.ok(!(await original.isVisible()));
  assert.deepEqual(display.stats.keys.filter(k => k.symbol === 0xff51).map(k => k.down), [true, false],
    "the previous account must release held keys on switch");
  await page.evaluate(id => document.addEventListener("click", () => {
    const start = performance.now();
    requestAnimationFrame(function measure() {
      const canvas = document.querySelector("#desktop-pane-" + id + " canvas");
      if (canvas?.offsetWidth) window.switchTime = performance.now() - start;
      else requestAnimationFrame(measure);
    });
  }, { capture: true, once: true }), instances[0].id);
  await select(0);
  await page.waitForFunction(() => window.switchTime !== undefined);
  console.log({ firstAnimationFrameMs: await page.evaluate(() => window.switchTime) });
  console.log({ starts: starts.length, connections: display.stats.connections });
  assert.equal(starts.length, 0, "selecting a running browser launched another job");
  assert.equal(display.stats.connections, 2, "switching back reconnected the display");
  assert.ok(await original.isVisible(), "the original canvas was discarded");
  await page.waitForFunction(() => document.activeElement.closest(".account-desktop-pane[data-focused=true] .account-desktop-screen") !== null);
  await page.locator("#desktop-pane-" + instances[1].id + " canvas").waitFor({ state: "detached", timeout: 9000 });
  assert.ok(await original.isVisible());
  await general();
  const web = page.locator(".remote-canvas canvas");
  await web.waitFor();
  await page.getByText("正在连接画面", { exact: true }).waitFor({ state: "hidden" });
  const webCanvas = await web.elementHandle();
  await select(0);
  assert.ok(await original.isVisible(), "return from general Firefox lost account display");
  await general();
  assert.ok(await webCanvas.isVisible(), "return from account lost general Firefox display");
  assert.equal(display.stats.connections, 3);
  // A guest lifecycle event invalidates the hidden display. Selecting a
  // stopped instance must still invoke the normal startup job.
  instances[0].running = false;
  state.status.desktop_catalog_revision = 1;
  await page.locator("#desktop-pane-" + instances[0].id + " canvas").waitFor({ state: "detached", timeout: 4000 });
  assert.ok(!(await original.evaluate(canvas => canvas.isConnected)));
  await select(0);
  assert.equal(starts.length, 1);
  assert.equal(display.stats.connections, 4);
  assert.deepEqual(errors, []);
} finally {
  await browser.close();
  await display.close();
}
