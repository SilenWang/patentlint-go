#!/usr/bin/env node
/* S5 dual-run UI evidence.

   Proves the optional Python-reference view is present, off by default, and
   fails closed with a structured code when Pyodide or the wheel is missing.
   A live Pyodide comparison needs Pyodide plus PatentLint's PolyForm-Strict
   wheel; neither is bundled, so this harness deliberately stops at the
   boundary and records it (see docs/dual-run.md).

     S4_VERSION=s4.0.0 pixi run web:build
     pixi run dualrun:web        # writes docs/evidence/s5/dualrun-web.json

   The comparison itself is covered without a browser by scripts/dualrun-diff-test.mjs. */
import { readFileSync, mkdirSync, writeFileSync } from "node:fs";
import { join, resolve, dirname } from "node:path";
import { fileURLToPath } from "node:url";
import { launch, sleep } from "./lib/cdp.mjs";
import { startServer } from "./lib/server.mjs";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const OUT = resolve(ROOT, process.env.S5_EVIDENCE || "docs/evidence/s5");

const results = [];
const failures = [];
function check(name, ok, detail) {
  results.push({ name, ok: Boolean(ok), detail });
  if (!ok) failures.push(`${name}: ${typeof detail === "string" ? detail : JSON.stringify(detail)}`);
  console.log(`${ok ? "PASS" : "FAIL"} ${name}${detail === undefined ? "" : " — " + (typeof detail === "string" ? detail : JSON.stringify(detail))}`);
}

const b64 = (path) => readFileSync(path).toString("base64");

async function main() {
  mkdirSync(OUT, { recursive: true });
  const server = await startServer(join(ROOT, "web"));
  const browser = await launch();
  const page = browser.page;
  const summary = { results, checks: {}, failures, consoleErrors: [] };
  try {
    await page.send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 1000, deviceScaleFactor: 1, mobile: false });
    await page.goto(server.url, 45000);
    await page.waitFor("window.PatentLint && window.PatentLint.state().ready === true", { timeout: 45000, label: "PatentLint ready" });

    // Analyze one frozen fixture so a Go report exists to compare against.
    const cnOk = b64(join(ROOT, "oracle/fixtures/cn_ok.docx"));
    const envelope = await page.evaluate(`(async () => {
      const bin = atob(${JSON.stringify(cnOk)});
      const bytes = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
      return window.PatentLint.analyze(bytes.buffer, "cn_ok.docx", "CN");
    })()`);
    check("fixture analysed before dual-run", envelope && envelope.ok === true, envelope && envelope.meta && envelope.meta.reportSha256);

    const panel = await page.evaluate(`(() => {
      const panel = document.getElementById("dualrun-panel");
      const enable = document.getElementById("dualrun-enable");
      const fields = document.getElementById("dualrun-fields");
      return {
        present: !!panel,
        visible: !!panel && !panel.hidden,
        checked: !!enable && enable.checked,
        fieldsHidden: !!fields && fields.hidden,
        runDisabled: document.getElementById("dualrun-run") ? document.getElementById("dualrun-run").disabled : null,
      };
    })()`);
    summary.checks.panel = panel;
    check("dual-run panel is present", panel.present && panel.visible, panel);
    check("dual-run is off by default", panel.checked === false && panel.fieldsHidden === true && panel.runDisabled === true, panel);

    // No configuration: structured refusal, not a crash and not a network call.
    const reportJSON = JSON.stringify(envelope.report);
    const notConfigured = await page.evaluate(`(() => {
      const bin = atob(${JSON.stringify(cnOk)});
      const bytes = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
      return window.PatentLint.dualRun({ goReport: ${reportJSON}, bytes: bytes.buffer, filename: "cn_ok.docx", jurisdiction: "CN" });
    })()`);
    summary.checks.not_configured = notConfigured;
    check("unconfigured dual-run fails closed", notConfigured.ok === false && notConfigured.error.code === "pyodide_not_configured", notConfigured.error);

    // Unreachable Pyodide URL: structured load failure, page still usable.
    const loadFailed = await page.evaluate(`(async () => {
      const bin = atob(${JSON.stringify(cnOk)});
      const bytes = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
      const wheel = new Uint8Array(1024);
      return window.PatentLint.dualRun({
        goReport: ${reportJSON}, bytes: bytes.buffer, filename: "cn_ok.docx", jurisdiction: "CN",
        pyodideIndexURL: "http://127.0.0.1:45999/pyodide/", wheelBytes: wheel, wheelName: "patentlint.whl",
      });
    })()`);
    summary.checks.load_failed = loadFailed;
    check("unreachable Pyodide is a structured error", loadFailed.ok === false && loadFailed.error.code === "pyodide_load_failed", loadFailed.error);

    const stillUsable = await page.evaluate(`(async () => {
      const bin = atob(${JSON.stringify(cnOk)});
      const bytes = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
      const env = await window.PatentLint.analyze(bytes.buffer, "cn_ok.docx", "CN");
      return { ok: env.ok, sha: env.meta && env.meta.reportSha256 };
    })()`);
    summary.checks.after_failure = stillUsable;
    check("analyzer still works after a dual-run failure", stillUsable.ok === true, stillUsable);

    await page.evaluate(`document.getElementById("dualrun-enable").click(); true`);
    await sleep(200);
    const expanded = await page.evaluate(`({
      fieldsHidden: document.getElementById("dualrun-fields").hidden,
      runDisabled: document.getElementById("dualrun-run").disabled,
    })`);
    check("enabling the view reveals the fields", expanded.fieldsHidden === false, expanded);

    // Hide it again and capture the default state as evidence.
    await page.evaluate(`document.getElementById("dualrun-enable").click(); document.getElementById("dualrun-panel").scrollIntoView(); true`);
    await sleep(300);
    await page.screenshot(join(OUT, "dualrun-ui.png"));

    // The unreachable-Pyodide step deliberately requests a dead local port.
    // Chrome records that failed subresource as a console error; it is the
    // injected failure, not a page bug, so it is recorded separately.
    const injected = /ERR_CONNECTION_REFUSED|ERR_UNSAFE_PORT|127\.0\.0\.1:45999/;
    const all = [...page.consoleErrors];
    summary.expectedLoadErrors = all.filter((e) => injected.test(String(e)));
    summary.consoleErrors = all.filter((e) => !injected.test(String(e)));
    check("only the injected Pyodide load fails", summary.consoleErrors.length === 0, summary.consoleErrors);
  } finally {
    writeFileSync(join(OUT, "dualrun-web.json"), JSON.stringify(summary, null, 2) + "\n");
    console.log(`evidence: ${OUT}/dualrun-web.json`);
    await browser.close();
    await server.close();
  }
  console.log(`\n${results.filter((r) => r.ok).length}/${results.length} checks passed`);
  if (failures.length) {
    console.log("failures:\n- " + failures.join("\n- "));
    process.exitCode = 1;
  }
}

main().catch((error) => {
  console.error(error.stack || error);
  process.exitCode = 1;
});
