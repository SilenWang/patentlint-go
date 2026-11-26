#!/usr/bin/env node
/* S4 browser evidence: offline reload, abnormal inputs, cancellation, low-end
   timings and the lazily loaded print/PDF package.

   Runs headless Chrome over the DevTools Protocol with no npm dependencies:

     pixi run web:build
     pixi run web:test                  # writes docs/evidence/s4/*.json + *.png

   Every input is generated into a temporary directory; the frozen oracle
   fixtures are only read. */
import { readFileSync, readdirSync, mkdirSync, mkdtempSync, statSync, writeFileSync } from "node:fs";
import { createHash } from "node:crypto";
import { spawnSync } from "node:child_process";
import { tmpdir } from "node:os";
import { join, resolve, dirname } from "node:path";
import { fileURLToPath } from "node:url";
import { launch, sleep } from "./lib/cdp.mjs";
import { startServer } from "./lib/server.mjs";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const OUT = resolve(ROOT, process.env.S4_EVIDENCE || "docs/evidence/s4");
const MAX_INPUT = 16 * 1024 * 1024;
const ANALYSIS_TIMEOUT = 30_000;

// M8 v1 gate, approved 2026-11-26 by Sylens Wong (SIL-1025 comment
// 01a2186a-0f26-7590-84d7-171757af03e2). The values are identical to the S4
// proposal; docs/m8-gate.md is the contract and changing one is a new M8
// version.
const M8 = {
  coreGzipBytes: 3 * 1024 * 1024,
  firstLoadBytes: 3.6 * 1024 * 1024,
  coldStartMs4x: 3000,
  analyzeCnOkMs4x: 1500,
  analyzeLongMs4x: 15000,
  repeatHeapDeltaBytes: 64 * 1024 * 1024,
  maxMainThreadGapMs: 500,
};

const results = [];
const failures = [];
function check(name, ok, detail) {
  results.push({ name, ok: Boolean(ok), detail });
  if (!ok) failures.push(`${name}: ${typeof detail === "string" ? detail : JSON.stringify(detail)}`);
  console.log(`${ok ? "PASS" : "FAIL"} ${name}${detail === undefined ? "" : " — " + (typeof detail === "string" ? detail : JSON.stringify(detail))}`);
}

const sha256 = (buffer) => createHash("sha256").update(buffer).digest("hex");
const b64 = (path) => readFileSync(path).toString("base64");
const readJSON = (path) => JSON.parse(readFileSync(path, "utf8"));

function generateInputs() {
  const dir = mkdtempSync(join(tmpdir(), "pl-s4-inputs-"));
  const python = process.env.PYTHON || "python";
  const run = spawnSync(python, ["scripts/gen-adversarial.py", "--out", dir], { cwd: ROOT, encoding: "utf8" });
  if (run.status !== 0) throw new Error(`gen-adversarial.py failed:\n${run.stdout}\n${run.stderr}`);
  console.log(run.stdout.trim());
  return dir;
}

async function waitReady(page, timeout = 45000) {
  await page.waitFor("window.PatentLint && window.PatentLint.state().ready === true", { timeout, label: "PatentLint ready" });
  return page.evaluate("window.PatentLint.state()");
}

async function analyze(page, name, bytesB64, jurisdiction, fileOverride) {
  const expression = `(async () => {
    const bin = atob(${JSON.stringify(bytesB64)});
    const bytes = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
    window.__gaps = { last: performance.now(), max: 0 };
    window.__gapTimer = setInterval(() => {
      const now = performance.now();
      window.__gaps.max = Math.max(window.__gaps.max, now - window.__gaps.last);
      window.__gaps.last = now;
    }, 50);
    const started = performance.now();
    let envelope;
    try {
      envelope = await window.PatentLint.analyze(bytes.buffer, ${JSON.stringify(fileOverride || name)}, ${JSON.stringify(jurisdiction)});
    } finally {
      clearInterval(window.__gapTimer);
    }
    const wallMs = Math.round(performance.now() - started);
    return {
      wallMs,
      maxGapMs: Math.round(window.__gaps.max),
      ok: !!(envelope && envelope.ok),
      code: envelope && envelope.error ? envelope.error.code : null,
      message: envelope && envelope.error ? envelope.error.message : null,
      sha: envelope && envelope.meta ? envelope.meta.reportSha256 : null,
      workerMs: envelope && envelope.meta ? envelope.meta.workerElapsedMs : null,
      heapBytes: envelope && envelope.meta ? envelope.meta.heapBytes : null,
      pageHeapBytes: performance.memory ? performance.memory.usedJSHeapSize : 0,
    };
  })()`;
  return page.evaluate(expression);
}

async function main() {
  mkdirSync(OUT, { recursive: true });
  const inputs = generateInputs();
  const release = readJSON(join(ROOT, "web/release.json"));
  const oracleSha = sha256(readFileSync(join(ROOT, "oracle/expected/fixtures/cn_ok.json")));
  const server = await startServer(join(ROOT, "web"));
  const browser = await launch();
  const page = browser.page;
  const summary = { release, m8: M8, results, checks: {}, offline: {}, abnormal: {}, bench: {}, pdf: {}, rollback: {} };

  try {
    await page.send("Emulation.setDeviceMetricsOverride", { width: 1280, height: 900, deviceScaleFactor: 1, mobile: false });
    server.reset();
    const t0 = Date.now();
    await page.goto(server.url, 45000);
    await waitReady(page);
    const firstLoadMs = Date.now() - t0;

    // Service worker installs all three package caches before it activates.
    await page.waitFor("navigator.serviceWorker.controller !== null || (async () => (await caches.keys()).includes('pl-core-v1'))()", { timeout: 30000, label: "service worker active" }).catch(() => {});
    await sleep(1200);
    const cacheState = await page.evaluate(`(async () => {
      const names = await caches.keys();
      const out = { names };
      for (const name of names) {
        const cache = await caches.open(name);
        out[name] = (await cache.keys()).map((request) => {
          const url = new URL(request.url);
          return url.pathname + url.search;
        });
      }
      return out;
    })()`);
    summary.checks.cacheState = cacheState;
    const coreKey = "/" + release.core.url.replace(/^\//, "");
    const cacheFor = (prefix) => cacheState.names.find((name) => name.startsWith(prefix));
    const coreCache = cacheFor("pl-core-");
    const pdfCache = cacheFor("pl-pdf-");
    check("service worker caches shell, core and pdf",
      Boolean(cacheFor("pl-shell-") && coreCache && pdfCache), cacheState.names);
    check("core package is precached", (cacheState[coreCache] || []).includes(coreKey), cacheState[coreCache]);
    check("pdf package is precached", (cacheState[pdfCache] || []).some((key) => key.includes("pdf-report")), cacheState[pdfCache]);

    // ---- UI run -----------------------------------------------------
    await page.setFileInput("#file-input", join(ROOT, "oracle/fixtures/cn_ok.docx"));
    await page.waitFor("!document.getElementById('analyze-button').disabled", { timeout: 10000, label: "analyze enabled" });
    const networkBefore = page.requests.length;
    await page.evaluate("document.getElementById('analyze-button').click()");
    await page.waitFor("document.getElementById('results').hidden === false", { timeout: 60000, label: "results rendered" });
    const ui = await page.evaluate(`({
      grade: document.getElementById('grade-letter').textContent,
      score: document.getElementById('grade-score').textContent,
      sub: document.getElementById('results-sub').textContent,
      groups: [...document.querySelectorAll('.check-group h4')].map((n) => n.textContent),
      all: document.querySelector('[data-count="all"]').textContent,
      fix: document.querySelector('[data-count="amend"]').textContent,
      review: document.querySelector('[data-count="verify"]').textContent,
      pass: document.querySelector('[data-count="pass"]').textContent,
      error: document.getElementById('error-box').hidden ? null : document.getElementById('error-box').innerText,
    })`);
    summary.checks.ui = ui;
    const uiNetwork = page.networkDuring(networkBefore);
    const initialLoadBytes = server.ledger.reduce((total, entry) => total + entry.bytes, 0);
    const initialLoadDetail = server.ledger.map((entry) => `${entry.path} ${entry.bytes}`);
    check("UI renders a graded report", ui.grade && /^[A-F]$/.test(ui.grade.trim()) && ui.error === null, ui);
    check("cn_ok exposes all 36 checks", ui.all.includes("36"), ui.all);
    check("no upload during analysis", uiNetwork.every((request) => request.method === "GET"), uiNetwork.map((r) => `${r.method} ${r.url}`));
    const uiSha = (ui.sub.match(/sha256 ([0-9a-f]+)/) || [])[1] || "";
    check("report sha matches the frozen oracle", oracleSha.startsWith(uiSha) && uiSha.length === 12, { uiSha, oracleSha: oracleSha.slice(0, 12) });
    await page.screenshot(join(OUT, "desktop-report.png"));

    // ---- Offline reload --------------------------------------------
    await page.setOffline(true);
    const offlineStarted = Date.now();
    await page.reload(45000);
    const offlineState = await waitReady(page);
    const offlineLoadMs = Date.now() - offlineStarted;
    const offline = await analyze(page, "cn_ok.docx", b64(join(ROOT, "oracle/fixtures/cn_ok.docx")), "CN");
    summary.offline = { loadMs: offlineLoadMs, state: offlineState, run: offline };
    check("offline reload boots the app", offlineState.ready === true, offlineState);
    check("offline analysis returns the oracle bytes", offline.ok && offline.sha === oracleSha, { sha: offline.sha, want: oracleSha });
    const pill = await page.evaluate("({state: document.getElementById('offline-pill').dataset.state, label: document.getElementById('offline-label').textContent})");
    check("offline state is visible", pill.state === "offline", pill);
    await page.setFileInput("#file-input", join(ROOT, "oracle/fixtures/cn_ok.docx"));
    await page.waitFor("!document.getElementById('analyze-button').disabled", { timeout: 10000 });
    await page.evaluate("document.getElementById('analyze-button').click()");
    await page.waitFor("document.getElementById('results').hidden === false", { timeout: 60000 });
    await page.screenshot(join(OUT, "offline-reload.png"));
    await page.setOffline(false);

    // ---- Abnormal inputs -------------------------------------------
    const abnormal = [];
    const b64file = (name) => b64(join(inputs, name));
    const cases = [
      ["truncated", b64file("truncated.docx"), "truncated.docx", "US", "not_word_package"],
      ["encrypted", b64file("encrypted.docx"), "encrypted.docx", "US", "encrypted_office"],
      ["zip-bomb", b64file("zip-bomb.docx"), "zip-bomb.docx", "US", "zip_limit_exceeded"],
      ["claim-cycle", b64(join(ROOT, "oracle/fixtures/us_cycle.docx")), "us_cycle.docx", "US", "claim_cycle"],
    ];
    for (const [name, bytes, file, jur, want] of cases) {
      const run = await analyze(page, file, bytes, jur);
      abnormal.push({ name, want, ...run });
      check(`abnormal ${name} → ${want}`, run.ok === false && run.code === want, run);
      check(`abnormal ${name} keeps the page responsive`, run.maxGapMs < M8.maxMainThreadGapMs, run.maxGapMs + " ms max main-thread gap");
    }

    // Oversized: allocate in the page so the evidence script does not ship 16 MiB.
    const oversize = await page.evaluate(`(async () => {
      const bytes = new Uint8Array(${MAX_INPUT + 1});
      const t0 = performance.now();
      const envelope = await window.PatentLint.analyze(bytes.buffer, 'oversize.docx', 'US');
      return { wallMs: Math.round(performance.now() - t0), ok: envelope.ok, code: envelope.error && envelope.error.code };
    })()`);
    abnormal.push({ name: "oversize", want: "input_too_large", ...oversize });
    summary.abnormal = abnormal;
    check("abnormal oversize → input_too_large", oversize.ok === false && oversize.code === "input_too_large", oversize);

    // Catastrophic-regex guard: 40 x 1 MiB unpunctuated runs. The point is not
    // that it succeeds, but that it ends and the main thread never blocks.
    const adversarial = await analyze(page, "adversarial.docx", b64file("adversarial.docx"), "US");
    abnormal.push({ name: "adversarial", want: "terminates", ...adversarial });
    check("adversarial input terminates inside the 30 s bound", adversarial.wallMs < ANALYSIS_TIMEOUT + 3000, adversarial.wallMs + " ms");
    check("adversarial input keeps the page responsive", adversarial.maxGapMs < M8.maxMainThreadGapMs, adversarial.maxGapMs + " ms max main-thread gap");
    check("adversarial input returns a structured outcome", adversarial.ok === true || ["timeout", "internal_error", "cancelled"].includes(adversarial.code), adversarial.code);
    const recovered = await analyze(page, "cn_ok.docx", b64(join(ROOT, "oracle/fixtures/cn_ok.docx")), "CN");
    check("analyzer recovers after adversarial input", recovered.ok && recovered.sha === oracleSha, recovered.code || recovered.sha);

    // ---- Timeout bound ---------------------------------------------
    // The 24 MiB draft cannot finish inside the 30 s bound. The page must
    // settle on the timeout error, stay responsive and accept the next run.
    const timedOut = await analyze(page, "slow.docx", b64file("slow.docx"), "US");
    abnormal.push({ name: "timeout", want: "timeout", ...timedOut });
    check("oversized slow draft hits the 30 s timeout", timedOut.code === "timeout" && timedOut.wallMs >= ANALYSIS_TIMEOUT && timedOut.wallMs < ANALYSIS_TIMEOUT + 5000, `${timedOut.code} in ${timedOut.wallMs} ms`);
    check("timeout does not freeze the page", timedOut.maxGapMs < M8.maxMainThreadGapMs, timedOut.maxGapMs + " ms max main-thread gap");
    const afterTimeout = await analyze(page, "cn_ok.docx", b64(join(ROOT, "oracle/fixtures/cn_ok.docx")), "CN");
    check("analyzer is usable after a timeout", afterTimeout.ok && afterTimeout.sha === oracleSha, afterTimeout.code || afterTimeout.sha);

    // UI error surface for an encrypted file.
    await page.setFileInput("#file-input", join(inputs, "encrypted.docx"));
    await page.waitFor("!document.getElementById('analyze-button').disabled", { timeout: 10000 });
    await page.evaluate("document.getElementById('analyze-button').click()");
    await page.waitFor("document.getElementById('error-box').hidden === false", { timeout: 30000, label: "error box" });
    const errorUI = await page.evaluate("({ title: document.getElementById('error-title').textContent, body: document.getElementById('error-body').textContent, code: document.getElementById('error-code').textContent })");
    check("UI shows an encrypted-document explanation", /password|encrypt/i.test(errorUI.body) && /encrypted_office/.test(errorUI.code), errorUI);
    await page.screenshot(join(OUT, "error-encrypted.png"));

    // ---- Cancellation ----------------------------------------------
    await page.setFileInput("#file-input", join(inputs, "slow.docx"));
    await page.waitFor("!document.getElementById('analyze-button').disabled", { timeout: 10000 });
    await page.evaluate("document.getElementById('analyze-button').click()");
    const cancelStarted = Date.now();
    await sleep(250);
    const cancelVisible = await page.evaluate("!document.getElementById('cancel-button').hidden");
    if (cancelVisible) await page.evaluate("document.getElementById('cancel-button').click()");
    await page.waitFor("document.getElementById('error-box').hidden === false || document.getElementById('results').hidden === false", { timeout: ANALYSIS_TIMEOUT + 5000, label: "cancel settles" });
    const cancelUI = await page.evaluate("({ code: document.getElementById('error-box').hidden ? null : document.getElementById('error-code').textContent, title: document.getElementById('error-title').textContent, busy: window.PatentLint.state().busy })");
    summary.checks.cancel = { visible: cancelVisible, ms: Date.now() - cancelStarted, ...cancelUI };
    check("cancel button appears during a long run", cancelVisible, cancelVisible);
    if (cancelVisible) check("cancel stops the run within 5 s", /cancelled/.test(cancelUI.code || "") && Date.now() - cancelStarted < 5000, cancelUI);
    const afterCancel = await analyze(page, "cn_ok.docx", b64(join(ROOT, "oracle/fixtures/cn_ok.docx")), "CN");
    check("analyzer is usable after cancel", afterCancel.ok && afterCancel.sha === oracleSha, afterCancel.code || afterCancel.sha);

    // ---- Low-end benchmark -----------------------------------------
    await page.setCPUThrottle(4);
    await page.send("Emulation.setDeviceMetricsOverride", { width: 412, height: 915, deviceScaleFactor: 2.625, mobile: true });
    const coldRequestIndex = page.requests.length;
    server.reset();
    const coldStarted = Date.now();
    await page.goto(server.url, 45000);
    const coldState = await waitReady(page);
    const coldStartMs = Date.now() - coldStarted;
    const cnRun = await analyze(page, "cn_ok.docx", b64(join(ROOT, "oracle/fixtures/cn_ok.docx")), "CN");
    const longBytes = b64file("long.docx");
    const longRuns = [];
    for (let i = 0; i < 3; i++) longRuns.push(await analyze(page, "long.docx", longBytes, "US"));
    const longSlow = await analyze(page, "slow.docx", b64file("slow.docx"), "US");
    const transferBytes = server.ledger.reduce((total, entry) => total + entry.bytes, 0);
    const transferDetail = server.ledger.map((entry) => `${entry.path} ${entry.bytes}`);
    const heapDelta = (longRuns[2].heapBytes || 0) - (longRuns[0].heapBytes || 0);
    const bench = {
      cpuThrottle: 4,
      viewport: "412x915@2.625",
      coldStartMs,
      workerInitMs: coldState.initMs,
      cnOkMs: cnRun.wallMs,
      longRuns,
      longMs: longRuns[1].wallMs,
      slowMs: longSlow.wallMs,
      initialLoadBytes,
      initialLoadDetail,
      transferBytes,
      transferDetail,
      heapDeltaBytes: heapDelta,
      coreGzipBytes: release.core.gzipBytes,
      errors: page.consoleErrors,
    };
    summary.bench = bench;
    check("cold start under 4x throttle", coldStartMs <= M8.coldStartMs4x, coldStartMs + " ms");
    check("cn_ok analysis under 4x throttle", cnRun.wallMs <= M8.analyzeCnOkMs4x, cnRun.wallMs + " ms");
    check("long document under 4x throttle", longRuns[1].wallMs <= M8.analyzeLongMs4x, longRuns[1].wallMs + " ms");
    check("repeated long runs do not grow the heap", heapDelta < M8.repeatHeapDeltaBytes, heapDelta + " bytes");
    check("core gzip size within budget", release.core.gzipBytes <= M8.coreGzipBytes, release.core.gzipBytes + " bytes");
    check("first-load transfer within budget", initialLoadBytes <= M8.firstLoadBytes, initialLoadBytes + " bytes (first load), " + transferBytes + " bytes (cached cold reload)");
    check("no console errors during the benchmark", page.consoleErrors.length === 0, page.consoleErrors);

    await page.setFileInput("#file-input", join(ROOT, "oracle/fixtures/us_clean.docx"));
    await page.waitFor("!document.getElementById('analyze-button').disabled", { timeout: 10000 });
    await page.evaluate("document.getElementById('analyze-button').click()");
    await page.waitFor("document.getElementById('results').hidden === false", { timeout: 60000 });
    await page.screenshot(join(OUT, "mobile-report.png"));
    summary.checks.benchPage = { firstLoadMs, offlineLoadMs, errors: page.consoleErrors };

    // ---- Lazy PDF package ------------------------------------------
    const stub = `window.__pdfCapture = { opened: 0, html: "" };
      window.open = () => {
        window.__pdfCapture.opened++;
        return {
          document: { readyState: "complete", open() {}, write(html) { window.__pdfCapture.html += html; }, close() {} },
          focus() {}, print() {}, addEventListener() {},
        };
      };`;
    const pdfPage = await browser.newPage(server.url, stub);
    await waitReady(pdfPage);
    await sleep(800);
    const requestsBefore = pdfPage.requests.filter((r) => r.url.includes("pdf-report")).length;
    await pdfPage.setFileInput("#file-input", join(ROOT, "oracle/fixtures/cn_ok.docx"));
    await pdfPage.waitFor("!document.getElementById('analyze-button').disabled", { timeout: 10000 });
    await pdfPage.evaluate("document.getElementById('analyze-button').click()");
    await pdfPage.waitFor("document.getElementById('results').hidden === false", { timeout: 60000 });
    const midRequests = pdfPage.requests.filter((r) => r.url.includes("pdf-report")).length;
    await pdfPage.evaluate("document.getElementById('pdf-button').click()");
    await pdfPage.waitFor("window.__pdfCapture && window.__pdfCapture.html.length > 1000", { timeout: 30000, label: "print view generated" });
    const pdf = await pdfPage.evaluate(`({
      version: window.PatentLintPDF ? window.PatentLintPDF.version : null,
      opened: window.__pdfCapture.opened,
      htmlBytes: window.__pdfCapture.html.length,
      hasChecks: window.__pdfCapture.html.includes("Checks"),
      hasCjk: /[\\u4e00-\\u9fff]/.test(window.__pdfCapture.html),
      scriptSrc: [...document.querySelectorAll('script[data-pdf-module]')].map((s) => s.src),
    })`);
    summary.pdf = { requestsBefore, midRequests, after: pdfPage.requests.filter((r) => r.url.includes("pdf-report")).length, ...pdf };
    check("PDF package is not loaded during analysis", requestsBefore === 0 && midRequests === 0, { requestsBefore, midRequests });
    check("PDF package loads on first export", summary.pdf.after > 0, summary.pdf.after);
    check("PDF print view is generated locally", pdf.opened === 1 && pdf.htmlBytes > 1000 && pdf.hasChecks, pdf);
    const printPage = await browser.newPage("about:blank");
    await printPage.evaluate(`document.open(); document.write(${JSON.stringify(await pdfPage.evaluate("window.__pdfCapture.html"))}); document.close(); true`);
    await sleep(500);
    await printPage.send("Emulation.setDeviceMetricsOverride", { width: 900, height: 1200, deviceScaleFactor: 1, mobile: false });
    await printPage.screenshot(join(OUT, "pdf-print-view.png"));

    // ---- Rollback mechanics ----------------------------------------
    const rollback = spawnSync(process.execPath, ["scripts/web-rollback-check.mjs"], { cwd: ROOT, encoding: "utf8" });
    summary.rollback = { status: rollback.status, output: (rollback.stdout + rollback.stderr).trim().split("\n").slice(-6) };
    check("core and pdf roll back independently", rollback.status === 0, summary.rollback.output);

    summary.firstLoadMs = firstLoadMs;
    summary.consoleErrors = [...page.consoleErrors, ...pdfPage.consoleErrors];
    check("no uncaught console errors in the whole run", summary.consoleErrors.length === 0, summary.consoleErrors);
  } finally {
    writeFileSync(join(OUT, "evidence.json"), JSON.stringify({ ...summary, failures }, null, 2) + "\n");
    const sizes = readdirSync(OUT).filter((name) => name.endsWith(".png")).map((name) => `${name} ${statSync(join(OUT, name)).size} B`);
    console.log("artifacts:\n  " + sizes.join("\n  "));
    console.log(`evidence: ${OUT}/evidence.json`);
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
