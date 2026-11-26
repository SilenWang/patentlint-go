#!/usr/bin/env node
/* Update-path evidence: a new release activates through the waiting worker,
   and a broken release leaves the working one in charge.

   Runs against a throwaway copy of web/ so the checkout is untouched:

     pixi run web:update-check
*/
import { cpSync, copyFileSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve, dirname } from "node:path";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { launch, sleep } from "./lib/cdp.mjs";
import { startServer } from "./lib/server.mjs";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const failures = [];
const check = (name, ok, detail) => {
  console.log(`${ok ? "PASS" : "FAIL"} ${name}${detail ? " — " + detail : ""}`);
  if (!ok) failures.push(name);
};
const py = (args) => {
  const run = spawnSync(process.env.PYTHON || "python", ["scripts/web_release.py", ...args], { cwd: ROOT, encoding: "utf8" });
  if (run.status !== 0) throw new Error(`web_release.py ${args.join(" ")}:\n${run.stdout}\n${run.stderr}`);
};

const site = mkdtempSync(join(tmpdir(), "pl-update-"));
cpSync(join(ROOT, "web"), site, { recursive: true, filter: (source) => !source.endsWith("/sw.js") });
const releasePath = join(site, "release.json");
const dist = join(site, "dist");
const v1 = JSON.parse(readFileSync(releasePath, "utf8"));

function publish(version, { breakCore = false } = {}) {
  copyFileSync(join(dist, v1.core.url.replace(/^\/dist\//, "")), join(dist, `core-${version}.wasm`));
  copyFileSync(join(dist, v1.core.wasmExec.replace(/^\/dist\//, "")), join(dist, `wasm_exec-${version}.js`));
  copyFileSync(join(dist, v1.pdf.url.replace(/^\/dist\//, "")), join(dist, `pdf-report-${version}.js`));
  py(["new", version, dist, releasePath]);
  if (breakCore) {
    const broken = JSON.parse(readFileSync(releasePath, "utf8"));
    broken.core.url = "/dist/core-does-not-exist.wasm";
    writeFileSync(releasePath, JSON.stringify(broken, null, 2));
  }
  py(["sw", releasePath, join(ROOT, "web/sw.template.js"), join(site, "sw.js")]);
}

const versionLabel = () => page.evaluate("document.getElementById('version-label').textContent");
let page;
let browser;
let server;

try {
  // The copy starts on the checkout's release; the update check repoints it.
  py(["sw", releasePath, join(ROOT, "web/sw.template.js"), join(site, "sw.js")]);
  server = await startServer(site);
  browser = await launch();
  page = browser.page;
  await page.goto(server.url, 45000);
  await page.waitFor("window.PatentLint && window.PatentLint.state().ready === true", { timeout: 45000 });
  await page.waitFor("navigator.serviceWorker.controller !== null", { timeout: 30000 });
  const before = await versionLabel();
  check("initial release is active", before === "v" + v1.app, before);

  // Publish v2 and let the page's registration check pick it up.
  publish("update2");
  await page.evaluate("navigator.serviceWorker.getRegistration().then((reg) => reg.update())");
  let waiting = null;
  let awaiting = null;
  for (let i = 0; i < 30; i++) {
    awaiting = await page.evaluate(`(async () => {
      const reg = await navigator.serviceWorker.getRegistration();
      return { waiting: !!reg.waiting, installing: !!reg.installing, active: !!reg.active, state: reg.installing && reg.installing.state,
               release: await (await fetch('/release.json', { cache: 'no-store' })).json().then((r) => r.app),
               caches: await caches.keys() };
    })()`);
    if (awaiting.waiting || awaiting.installing) { waiting = awaiting; break; }
    await sleep(500);
  }
  if (!waiting) console.log("no waiting worker:", JSON.stringify(awaiting));
  await page.waitFor("document.getElementById('update-banner').hidden === false", { timeout: 15000, label: "update banner" }).catch(() => {});
  const banner = await page.evaluate("!document.getElementById('update-banner').hidden");
  check("update banner appears", banner, banner);
  await page.evaluate("document.getElementById('update-button').click()");
  await page.waitFor("window.PatentLint && document.getElementById('version-label').textContent === 'vupdate2'", { timeout: 45000, label: "v2 active" });
  check("new release activates after reload", (await versionLabel()) === "vupdate2", await versionLabel());
  const coreList = `(async () => {
    const rel = await (await fetch('/release.json')).json();
    return (await (await caches.open('pl-core-' + rel.id)).keys()).map((r) => new URL(r.url).pathname);
  })()`;
  await page.waitFor(`(async () => (await ${coreList}).some((path) => path.includes('core-update2.wasm')))()`, { timeout: 15000, label: "v2 core cached" }).catch(() => {});
  const afterUpgrade = await page.evaluate("(async () => ({ caches: await caches.keys(), core: await " + coreList + " }))()");
  check("v2 core is cached", afterUpgrade.core.some((path) => path.includes("core-update2.wasm")), afterUpgrade.core.join(", "));

  // A broken v3 must not replace the working v2.
  publish("broken3", { breakCore: true });
  await page.evaluate("navigator.serviceWorker.getRegistration().then((reg) => reg.update())");
  await sleep(4000);
  const afterBroken = await versionLabel();
  check("broken release does not activate", afterBroken === "vupdate2", afterBroken);
  const cachesAfterBroken = await page.evaluate(coreList);
  check("broken release leaves the v2 core cached", cachesAfterBroken.some((path) => path.includes("core-update2.wasm")), cachesAfterBroken.join(", "));

  // Still fully usable offline.
  await page.setOffline(true);
  await page.reload(45000);
  await page.waitFor("window.PatentLint && window.PatentLint.state().ready === true", { timeout: 45000 });
  const offline = await page.evaluate(`(async () => {
    const bin = atob("${readFileSync(join(ROOT, "oracle/fixtures/cn_ok.docx")).toString("base64")}");
    const bytes = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
    const env = await window.PatentLint.analyze(bytes.buffer, "cn_ok.docx", "CN");
    return { ok: env.ok, sha: env.ok ? env.meta.reportSha256 : env.error.code };
  })()`);
  check("failed update still loads and analyzes offline", offline.ok && /^[0-9a-f]{64}$/.test(offline.sha), offline.sha);
  await page.screenshot(join(ROOT, "docs/evidence/s4/update-after-failed-release.png"));
} finally {
  if (browser) await browser.close();
  if (server) await server.close();
  rmSync(site, { recursive: true, force: true });
}

if (failures.length) {
  console.error(`${failures.length} update check(s) failed`);
  process.exit(1);
}
console.log("== web:update-check: ok ==");
