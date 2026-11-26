#!/usr/bin/env node
/* S5 dual-run UI evidence.

   Proves the optional Python-reference view is present, off by default, and
   fails closed with a structured code when Pyodide or the wheel is missing.
   It also drives the Pyodide-free tail of the dual run (`compareReports`) in
   Chromium with a stub Python output, so the browser SHA-256 path and the
   difference report are exercised for real: the regression that the S5 audit
   missed was `crypto.subtle.digest` rejecting a string only in the browser.

   A live Pyodide session still needs Pyodide plus PatentLint's PolyForm-Strict
   wheel; neither is bundled, so the network/install leg stops at that boundary
   (see docs/dual-run.md).

     S4_VERSION=s4.0.0 pixi run web:build
     pixi run dualrun:web        # writes docs/evidence/s5/dualrun-web.json

   The comparator contract against the Go implementation is covered without a
   browser by scripts/dualrun-diff-test.mjs. */
import { readFileSync, mkdirSync, writeFileSync } from "node:fs";
import { createHash } from "node:crypto";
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

    const reportJSON = JSON.stringify(envelope.report);
    const reportSHA = createHash("sha256").update(reportJSON + "\n", "utf8").digest("hex");

    // Regression: the dual-run tail used to pass JSON *strings* to
    // crypto.subtle.digest, which only accepts bytes in the browser. Node's
    // Buffer.from(string) hid it. Drive the real hash + compare path in
    // Chromium with a stub Python output that is byte-identical to the Go
    // report: this is the step that MUST succeed for a live run to finish.
    const selfStub = await page.evaluate(`(async () => {
      const go = ${reportJSON};
      return window.PatentLint.dualRunCompare(go, JSON.stringify(go) + "\\n");
    })()`);
    summary.checks.compare_self = {
      ok: selfStub.ok,
      identical: selfStub.identical,
      byteIdentical: selfStub.byteIdentical,
      left_sha256: selfStub.left_sha256,
      right_sha256: selfStub.right_sha256,
      differences: selfStub.differences && selfStub.differences.length,
    };
    check(
      "browser compare tail hashes UTF-8 strings and completes",
      selfStub.ok === true && selfStub.identical === true && selfStub.byteIdentical === true &&
        selfStub.differences.length === 0 && selfStub.left_sha256 === reportSHA &&
        selfStub.right_sha256 === reportSHA,
      summary.checks.compare_self,
    );

    // Stub Python output = the frozen oracle text for the same document. It
    // carries pydantic's `20.0` spelling while the Go report re-serialised in
    // the browser carries `20`; the five effective_weight fields must be
    // reported, not hidden, and never silently absorbed.
    const oracleText = readFileSync(join(ROOT, "oracle/expected/fixtures/cn_ok.json"), "utf8");
    const oracleSHA = createHash("sha256").update(oracleText, "utf8").digest("hex");
    const spellingStub = await page.evaluate(`(async () => {
      const go = ${reportJSON};
      return window.PatentLint.dualRunCompare(go, ${JSON.stringify(oracleText)});
    })()`);
    summary.checks.compare_number_spelling = {
      ok: spellingStub.ok,
      identical: spellingStub.identical,
      byteIdentical: spellingStub.byteIdentical,
      left_sha256: spellingStub.left_sha256,
      right_sha256: spellingStub.right_sha256,
      unclassified: spellingStub.unclassified.length,
      paths: spellingStub.unclassified.map((d) => d.path),
    };
    check(
      "number-spelling differences reach the difference report",
      spellingStub.ok === true && spellingStub.identical === false && spellingStub.byteIdentical === false &&
        spellingStub.unclassified.length === 5 &&
        spellingStub.unclassified.every((d) => /\.effective_weight$/.test(d.path)) &&
        spellingStub.left_sha256 === reportSHA && spellingStub.right_sha256 === oracleSHA,
      summary.checks.compare_number_spelling,
    );

    // micropip rejects non-PEP-427 names with an opaque traceback; the UI must
    // return a structured, actionable error instead.
    const badWheelName = await page.evaluate(`(() => {
      const bin = atob(${JSON.stringify(cnOk)});
      const bytes = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
      return window.PatentLint.dualRun({
        goReport: ${reportJSON}, bytes: bytes.buffer, filename: "cn_ok.docx", jurisdiction: "CN",
        pyodideIndexURL: "http://127.0.0.1:45999/pyodide/", wheelBytes: new Uint8Array(16), wheelName: "patentlint.whl",
      });
    })()`);
    summary.checks.bad_wheel_name = badWheelName;
    check(
      "non-PEP-427 wheel name is a structured error",
      badWheelName.ok === false && badWheelName.error.code === "python_wheel_name_invalid" &&
        /patentlint-1\.0\.0-py3-none-any\.whl/.test(badWheelName.error.message),
      badWheelName.error,
    );

    // No configuration: structured refusal, not a crash and not a network call.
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
        pyodideIndexURL: "http://127.0.0.1:45999/pyodide/", wheelBytes: wheel, wheelName: "patentlint-1.0.0-py3-none-any.whl",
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
