/* PatentLint local analyzer.
   No dependencies, no build step, no network I/O from application code:
   release.json names the versioned WASM core and the optional PDF module. */
(() => {
  "use strict";

  const MAX_INPUT_BYTES = 16 * 1024 * 1024;
  const ANALYSIS_TIMEOUT_MS = 30_000;
  const READY_TIMEOUT_MS = 20_000;
  const JS_HEAP_WARN_BYTES = 320 * 1024 * 1024;

  const JURISDICTION_LABEL = {
    US: "US · USPTO",
    EPC: "EPC · EPO",
    CN: "CN · CNIPA",
    TW: "TW · TIPO",
  };

  const STATUS_LABEL = { pass: "Pass", verify: "Review", amend: "Fix" };
  const STATUS_ORDER = { amend: 0, verify: 1, pass: 2 };

  const $ = (id) => document.getElementById(id);

  const state = {
    release: null,
    file: null,
    fileBuffer: null,
    detectedJurisdiction: "",
    busy: false,
    report: null,
    meta: null,
    filter: "all",
    checks: [],
    pdfModule: null,
  };

  /* ------------------------------------------------------------------ */
  /* Worker manager                                                      */
  /* ------------------------------------------------------------------ */

  class CoreWorker {
    constructor(config) {
      this.config = config;
      this.worker = null;
      this.readyPromise = null;
      this.pending = new Map();
      this.nextID = 1;
      this.build = "";
      this.lastHeapBytes = 0;
    }

    async start() {
      if (this.readyPromise) return this.readyPromise;
      this.readyPromise = new Promise((resolve, reject) => {
        let worker;
        try {
          worker = new Worker("/worker.js");
        } catch (err) {
          reject(normalizeError("worker_init_failed", "The analyzer worker could not be started.", err));
          return;
        }
        this.worker = worker;
        let settled = false;
        const timer = setTimeout(() => {
          if (settled) return;
          settled = true;
          this.terminate();
          reject(normalizeError("worker_timeout", "The analyzer did not finish starting. Check that the app finished downloading, then retry."));
        }, READY_TIMEOUT_MS);

        worker.addEventListener("message", (event) => {
          const msg = event.data || {};
          if (!settled && msg.type === "ready") {
            settled = true;
            clearTimeout(timer);
            this.build = msg.build || "";
            this.initInfo = msg;
            resolve(msg);
            return;
          }
          if (!settled && msg.type === "init-error") {
            settled = true;
            clearTimeout(timer);
            this.terminate();
            reject(msg.error || normalizeError("worker_init_failed", "The analyzer could not start."));
            return;
          }
          this.onMessage(msg);
        });
        worker.addEventListener("error", (event) => {
          if (!settled) {
            settled = true;
            clearTimeout(timer);
            this.terminate();
            reject(normalizeError("worker_init_failed", "The analyzer worker crashed while starting.", event.message || ""));
          }
        });
        worker.postMessage({ type: "init", ...this.config });
      });
      this.readyPromise.catch(() => { this.readyPromise = null; });
      return this.readyPromise;
    }

    onMessage(msg) {
      if (msg.type === "progress") {
        const entry = this.pending.get(msg.id);
        if (entry && entry.onProgress) entry.onProgress(msg.stage);
        return;
      }
      if (msg.type === "result" || msg.type === "internal-error") {
        const entry = this.pending.get(msg.id);
        if (!entry) return;
        this.pending.delete(msg.id);
        clearTimeout(entry.timer);
        if (msg.type === "internal-error") {
          entry.resolve(failureEnvelope(msg.error || normalizeError("internal_error", "The analyzer crashed and was restarted. Try again.")));
          this.restart();
        } else {
          if (msg.envelope && msg.envelope.meta && msg.envelope.meta.heapBytes) {
            this.lastHeapBytes = msg.envelope.meta.heapBytes;
          }
          entry.resolve(msg.envelope);
        }
      }
    }

    async analyze(bytes, filename, jurisdiction, onProgress) {
      await this.start();
      if (this.pending.size > 0) {
        return failureEnvelope(normalizeError("busy", "An analysis is already running. Wait for it to finish or cancel it."));
      }
      const id = this.nextID++;
      return new Promise((resolve) => {
        const timer = setTimeout(() => {
          this.pending.delete(id);
          this.restart();
          resolve(failureEnvelope(normalizeError("timeout",
            "The analysis exceeded " + Math.round(ANALYSIS_TIMEOUT_MS / 1000) + " seconds and was stopped. Very large or malformed documents can do this; the page stayed responsive.")));
        }, ANALYSIS_TIMEOUT_MS);
        this.pending.set(id, { resolve, timer, onProgress });
        try {
          this.worker.postMessage({ type: "analyze", id, bytes, filename, jurisdiction }, [bytes]);
        } catch (err) {
          clearTimeout(timer);
          this.pending.delete(id);
          resolve(failureEnvelope(normalizeError("worker_error", "The analyzer could not receive the file.", String(err && err.message || err))));
        }
      });
    }

    cancel() {
      if (this.pending.size === 0) return false;
      for (const [id, entry] of this.pending) {
        clearTimeout(entry.timer);
        entry.resolve(failureEnvelope(normalizeError("cancelled", "Analysis cancelled. The worker was restarted; the page is ready.")));
        this.pending.delete(id);
      }
      this.restart();
      return true;
    }

    restart() {
      this.terminate();
      this.readyPromise = null;
    }

    terminate() {
      if (this.worker) {
        this.worker.terminate();
        this.worker = null;
      }
    }
  }

  function normalizeError(code, message, detail) {
    const error = { code, message };
    if (detail) error.details = { detail: String(detail) };
    return error;
  }

  function failureEnvelope(error) {
    return { ok: false, error };
  }

  let core = null;

  /* ------------------------------------------------------------------ */
  /* Release + service worker                                            */
  /* ------------------------------------------------------------------ */

  async function loadRelease() {
    const res = await fetch("/release.json", { cache: "no-store" });
    if (!res.ok) throw new Error("release.json: HTTP " + res.status);
    const release = await res.json();
    if (!release.core || !release.core.url || !release.core.sha256) {
      throw new Error("release.json is missing the core package description");
    }
    return release;
  }

  function artifactURL(artifact) {
    return artifact.url;
  }

  function renderVersions() {
    const rel = state.release;
    if (!rel) return;
    $("version-label").textContent = "v" + rel.app;
    $("footer-versions").textContent = [
      "app " + rel.app,
      "core " + rel.core.version,
      "pdf " + rel.pdf.version,
    ].join(" · ");
  }

  async function registerServiceWorker() {
    if (!("serviceWorker" in navigator)) return;
    try {
      const hadController = !!navigator.serviceWorker.controller;
      const reg = await navigator.serviceWorker.register("/sw.js", { scope: "/" });
      const showWaiting = () => {
        if (reg.waiting) $("update-banner").hidden = false;
      };
      showWaiting();
      reg.addEventListener("updatefound", () => {
        const installing = reg.installing;
        if (!installing) return;
        installing.addEventListener("statechange", () => {
          if (installing.state === "installed" && navigator.serviceWorker.controller) showWaiting();
        });
      });
      let reloading = false;
      const reloadForUpdate = () => {
        if (reloading) return;
        reloading = true;
        location.reload();
      };
      navigator.serviceWorker.addEventListener("controllerchange", () => {
        $("update-banner").hidden = true;
        if (hadController) reloadForUpdate();
      });
      setTimeout(() => reg.update().catch(() => {}), 1500);
      return reg;
    } catch (err) {
      console.warn("service worker registration failed", err);
      return null;
    }
  }

  function watchNetwork() {
    const update = () => {
      const online = navigator.onLine;
      const pill = $("offline-pill");
      pill.dataset.state = online ? "online" : "offline";
      $("offline-label").textContent = online ? "Online" : "Offline";
      pill.title = online
        ? "Online. The analyzer still runs locally."
        : "Offline. Cached analyzer keeps working.";
    };
    window.addEventListener("online", update);
    window.addEventListener("offline", update);
    update();
  }

  /* ------------------------------------------------------------------ */
  /* File selection                                                      */
  /* ------------------------------------------------------------------ */

  function detectJurisdiction(filename) {
    const base = filename.split(/[\\/]/).pop().toLowerCase();
    if (base.startsWith("epc_")) return "EPC";
    if (base.startsWith("cn_")) return "CN";
    if (base.startsWith("tw_")) return "TW";
    return "US";
  }

  function formatBytes(bytes) {
    if (bytes >= 1024 * 1024) return (bytes / (1024 * 1024)).toFixed(1) + " MiB";
    if (bytes >= 1024) return (bytes / 1024).toFixed(1) + " KiB";
    return bytes + " B";
  }

  async function selectFile(file) {
    if (!file) return;
    hideError();
    if (file.size > MAX_INPUT_BYTES) {
      showError(normalizeError("input_too_large",
        "This file is " + formatBytes(file.size) + "; the browser analyzer accepts up to " + formatBytes(MAX_INPUT_BYTES) + "."));
      return;
    }
    state.file = file;
    state.detectedJurisdiction = detectJurisdiction(file.name);
    $("dropzone").dataset.state = "filled";
    const note = $("file-note");
    note.hidden = false;
    note.textContent = "";
    const name = document.createElement("strong");
    name.textContent = file.name;
    note.append(name, document.createTextNode(" · " + formatBytes(file.size) + " · detected " + state.detectedJurisdiction));
    $("analyze-button").disabled = state.busy || !file;
    try {
      state.fileBuffer = await file.arrayBuffer();
    } catch (err) {
      state.fileBuffer = null;
      showError(normalizeError("read_failed", "The browser could not read this file.", String(err)));
    }
  }

  function clearFile() {
    state.file = null;
    state.fileBuffer = null;
    $("file-input").value = "";
    $("dropzone").dataset.state = "idle";
    $("file-note").hidden = true;
    $("analyze-button").disabled = true;
  }

  function setBusy(busy, label) {
    state.busy = busy;
    $("analyze-button").disabled = busy || !state.file;
    $("cancel-button").hidden = !busy;
    $("status").hidden = !busy;
    if (busy && label) $("status-text").textContent = label;
    $("analyze-button").textContent = busy ? "Analyzing…" : "Analyze draft";
  }

  /* ------------------------------------------------------------------ */
  /* Errors                                                              */
  /* ------------------------------------------------------------------ */

  const ERROR_TITLE = {
    timeout: "Analysis stopped after the time limit",
    cancelled: "Analysis cancelled",
    input_too_large: "File is too large for the browser analyzer",
    worker_init_failed: "Analyzer could not start",
    worker_timeout: "Analyzer took too long to start",
    integrity_error: "Analyzer package failed its integrity check",
    core_unavailable: "Analyzer package is not available offline",
    pdf_blocked: "The browser blocked the print view",
    pdf_unavailable: "The PDF export package is not available offline",
    claim_cycle: "The claims form a dependency loop",
  };

  function showError(error) {
    $("error-box").hidden = false;
    $("error-title").textContent = ERROR_TITLE[error.code] || "This draft could not be analyzed";
    $("error-body").textContent = error.message || "Unknown error.";
    const details = error.details && error.details.detail ? " · " + error.details.detail : "";
    $("error-code").textContent = "code: " + error.code + details;
  }

  function hideError() {
    $("error-box").hidden = true;
  }

  /* ------------------------------------------------------------------ */
  /* Analysis flow                                                       */
  /* ------------------------------------------------------------------ */

  async function runAnalysis() {
    if (!state.file || !state.fileBuffer || state.busy) return;
    hideError();
    $("results").hidden = true;
    state.report = null;
    setBusy(true, "Preparing the local analyzer…");
    const jurisdiction = $("jurisdiction").value || state.detectedJurisdiction;
    const started = performance.now();
    let result;
    try {
      await core.start();
      $("status-text").textContent = "Analyzing on this device…";
      result = await core.analyze(state.fileBuffer.slice(0), state.file.name, jurisdiction, () => {
        $("status-text").textContent = "Analyzing " + state.file.name + "…";
      });
    } catch (error) {
      result = failureEnvelope(serializeError(error));
    }
    setBusy(false);
    const wallMs = Math.round(performance.now() - started);
    if (!result || result.ok !== true) {
      showError((result && result.error) || normalizeError("analysis_failed", "This document could not be analyzed."));
      return;
    }
    state.report = result.report;
    state.meta = Object.assign({}, result.meta, { wallMs });
    renderReport(result.report, state.meta);
  }

  function serializeError(error) {
    if (error && error.code) return { code: error.code, message: error.message, details: error.details };
    return normalizeError("worker_init_failed", "The analyzer could not be started.", String(error && error.message || error));
  }

  /* ------------------------------------------------------------------ */
  /* Report rendering                                                    */
  /* ------------------------------------------------------------------ */

  function el(tag, attrs, ...children) {
    const node = document.createElement(tag);
    if (attrs) {
      for (const [key, value] of Object.entries(attrs)) {
        if (value === undefined || value === null || value === false) continue;
        if (key === "class") node.className = value;
        else if (key === "text") node.textContent = value;
        else if (key === "data") for (const [k, v] of Object.entries(value)) node.dataset[k] = v;
        else node.setAttribute(key, value === true ? "" : String(value));
      }
    }
    for (const child of children) {
      if (child === null || child === undefined) continue;
      node.append(child instanceof Node ? child : document.createTextNode(String(child)));
    }
    return node;
  }

  function statusChip(status) {
    const cls = status === "amend" ? "chip-fix" : status === "verify" ? "chip-review" : "chip-pass";
    return el("span", { class: "chip " + cls, text: STATUS_LABEL[status] || status });
  }

  function collectChecks(report) {
    const buckets = [
      ["Specification", report.specification_checks],
      ["Claims", report.claims_checks],
      ["Drawings", report.drawings_checks],
      ["Abstract", report.abstract_checks],
    ];
    const checks = [];
    for (const [group, items] of buckets) {
      for (const item of items || []) checks.push({ group, item });
    }
    for (const issue of report.antecedent_basis_issues || []) {
      checks.push({
        group: "Antecedent basis",
        item: {
          status: "verify",
          message: "Claim " + issue.claim_id + " uses “" + (issue.term || issue.reference_form || "") + "” without an earlier introduction.",
          message_key: issue.message_key || "antecedent_basis",
        },
      });
    }
    for (const term of report.unsupported_terms || []) {
      checks.push({
        group: "Specification support",
        item: {
          status: "verify",
          message: "Claim " + term.claim_number + " uses “" + term.phrase + "”, which was not found in the supported description.",
          message_key: "unsupported_term",
        },
      });
    }
    return checks;
  }

  function renderReport(report, meta) {
    state.checks = collectChecks(report);
    $("results").hidden = false;
    $("results-jurisdiction").textContent = JURISDICTION_LABEL[report.jurisdiction] || report.jurisdiction;
    const subParts = [state.file ? state.file.name : ""];
    if (meta && meta.wallMs !== undefined) subParts.push(meta.wallMs + " ms wall time");
    if (meta && meta.elapsedMs !== undefined) subParts.push(meta.elapsedMs + " ms engine");
    if (meta && meta.reportSha256) subParts.push("sha256 " + meta.reportSha256.slice(0, 12));
    $("results-sub").textContent = subParts.filter(Boolean).join(" · ");

    renderGrade(report);
    renderStats(report);
    renderSectionGrades(report);
    renderChecks();
    renderExtras(report, meta);
    $("pdf-button").disabled = false;
    $("results").scrollIntoView({ behavior: "smooth", block: "start" });
  }

  function renderGrade(report) {
    const rubric = report.rubric_grade || {};
    const letterNode = $("grade-letter");
    const letter = rubric.letter || "—";
    letterNode.textContent = letter;
    const fixes = state.checks.filter((c) => c.item.status === "amend").length;
    const reviews = state.checks.filter((c) => c.item.status === "verify").length;
    letterNode.dataset.band = fixes > 0 ? "fix" : reviews > 0 ? "review" : "pass";
    $("grade-score").textContent = rubric.score !== undefined ? "Score " + rubric.score + " / 100" : "Score unavailable";
    const cap = [];
    if (rubric.cap_reason) cap.push(rubric.cap_reason);
    if (rubric.completeness_gap) cap.push(rubric.completeness_gap);
    $("grade-cap").textContent = cap.join(" · ") || "No grading cap applied.";
  }

  function renderStats(report) {
    const grid = $("stat-grid");
    grid.textContent = "";
    const stats = [
      ["Paragraphs", report.paragraph_count],
      ["Claims", report.total_claims],
      ["Independent", report.independent_count],
      ["Dependent", report.dependent_count],
      ["Figures", report.figure_count],
      ["Abstract words", report.abstract_word_count],
    ];
    for (const [label, value] of stats) {
      grid.append(el("div", null,
        el("dt", { text: label }),
        el("dd", { text: value === undefined || value === null ? "—" : String(value) })));
    }
  }

  function renderSectionGrades(report) {
    const wrap = $("section-grades");
    wrap.textContent = "";
    const sections = (report.rubric_grade && report.rubric_grade.section_grades) || [];
    for (const section of sections) {
      const counts = [];
      if (section.fix_count) counts.push(section.fix_count + " fix");
      if (section.review_count) counts.push(section.review_count + " review");
      if (!counts.length) counts.push(section.pass_count + " pass");
      wrap.append(el("div", { class: "section-grade" },
        el("p", { class: "sg-name", text: String(section.section).replace(/_/g, " ") }),
        el("p", { class: "sg-score", text: section.applicable === false ? "n/a" : section.score + " / 100" }),
        el("p", { class: "sg-counts", text: counts.join(" · ") })
      ));
    }
  }

  function renderChecks() {
    const counts = { all: state.checks.length, amend: 0, verify: 0, pass: 0 };
    for (const check of state.checks) counts[check.item.status] = (counts[check.item.status] || 0) + 1;
    for (const key of Object.keys(counts)) {
      const node = document.querySelector('[data-count="' + key + '"]');
      if (node) node.textContent = "(" + counts[key] + ")";
    }
    const groups = new Map();
    for (const check of state.checks) {
      if (state.filter !== "all" && check.item.status !== state.filter) continue;
      if (!groups.has(check.group)) groups.set(check.group, []);
      groups.get(check.group).push(check.item);
    }
    const wrap = $("check-groups");
    wrap.textContent = "";
    for (const [group, items] of groups) {
      items.sort((a, b) => (STATUS_ORDER[a.status] ?? 9) - (STATUS_ORDER[b.status] ?? 9));
      const list = el("ul", { class: "check-list" });
      for (const item of items) {
        list.append(el("li", { class: "check-item" },
          statusChip(item.status),
          el("div", { class: "check-body" },
            el("p", { class: "check-message", text: item.message || "" }),
            item.message_key ? el("p", { class: "check-meta", text: item.message_key }) : null
          )
        ));
      }
      wrap.append(el("section", { class: "check-group" }, el("h4", { text: group }), list));
    }
    $("filter-empty").hidden = groups.size > 0;
  }

  function renderExtras(report, meta) {
    const wrap = $("report-extras");
    wrap.textContent = "";

    if (report.claim_trees && report.claim_trees.length) {
      const card = el("div", { class: "extra-card" }, el("h3", { text: "Claim trees" }));
      for (const tree of report.claim_trees) {
        card.append(el("p", { class: "check-meta", text: tree.label }));
        const table = el("table", null,
          el("thead", null, el("tr", null,
            el("th", { text: "Claim" }), el("th", { text: "Type" }), el("th", { text: "Chain" }))));
        const body = el("tbody");
        for (const row of tree.rows || []) {
          body.append(el("tr", null,
            el("td", { text: row.claim_id }),
            el("td", { text: row.claim_type }),
            el("td", { class: "chain", text: row.chain })));
        }
        table.append(body);
        card.append(el("div", { class: "table-wrap" }, table));
      }
      wrap.append(card);
    }

    const flags = [];
    if (report.has_tracked_changes) flags.push("The document contains tracked changes; review the accepted text before filing.");
    if (report.has_scanned_fallback) flags.push("The document appears to be a scan or image-only fallback, so text checks may be incomplete.");
    if (report.jurisdiction_mismatch) flags.push("The draft looks like it belongs to another jurisdiction" + (report.suggested_jurisdiction ? " (" + report.suggested_jurisdiction + ")" : "") + ".");
    if (report.epc_unsupported_language) flags.push("EPC v1 checks English drafts only; this document is " + report.epc_unsupported_language + ".");
    if (!report.likely_patent) flags.push("This does not look like a patent draft" + (report.patent_detection_reason ? " (" + report.patent_detection_reason + ")" : "") + ".");
    if (report.unsupported_terms && report.unsupported_terms.length) {
      flags.push(report.unsupported_terms.length + " claim term(s) were not found in the supported description.");
    }
    if (flags.length) {
      const card = el("div", { class: "extra-card" }, el("h3", { text: "Document notes" }));
      const list = el("ul");
      for (const flag of flags) list.append(el("li", { text: flag }));
      card.append(list);
      wrap.append(card);
    }

    const metaCard = el("div", { class: "extra-card" }, el("h3", { text: "Analysis metadata" }));
    const rows = [
      ["Engine build", (meta && meta.build) || core.build || "—"],
      ["Core package", state.release ? state.release.core.version : "—"],
      ["Report sha256", (meta && meta.reportSha256) || "—"],
      ["Input bytes", (meta && meta.inputBytes) !== undefined ? String(meta.inputBytes) : "—"],
      ["Worker heap after run", core.lastHeapBytes ? formatBytes(core.lastHeapBytes) : "not exposed by this browser"],
    ];
    const list = el("ul");
    for (const [key, value] of rows) {
      list.append(el("li", null, el("strong", { text: key + ": " }), el("code", { text: String(value) })));
    }
    metaCard.append(list);
    wrap.append(metaCard);
  }

  /* ------------------------------------------------------------------ */
  /* PDF export (lazy, independently cached)                             */
  /* ------------------------------------------------------------------ */

  function loadPDFModule() {
    if (state.pdfModule) return Promise.resolve(state.pdfModule);
    const pdf = state.release.pdf;
    return new Promise((resolve, reject) => {
      const existing = document.querySelector('script[data-pdf-module]');
      if (existing) {
        existing.addEventListener("load", () => resolve(window.PatentLintPDF));
        existing.addEventListener("error", () => reject(new Error("pdf module failed to load")));
        return;
      }
      const script = document.createElement("script");
      script.src = artifactURL(pdf);
      script.async = true;
      script.dataset.pdfModule = "1";
      script.addEventListener("load", () => {
        if (!window.PatentLintPDF) {
          reject(new Error("pdf module did not register"));
          return;
        }
        state.pdfModule = window.PatentLintPDF;
        resolve(state.pdfModule);
      });
      script.addEventListener("error", () => reject(new Error("pdf module failed to load (offline and not cached?)")));
      document.head.append(script);
    });
  }

  async function exportPDF() {
    if (!state.report) return;
    const button = $("pdf-button");
    const original = button.textContent;
    button.disabled = true;
    button.textContent = "Preparing PDF…";
    // Open synchronously, while the click still counts as a user gesture:
    // opening after the module fetch is usually blocked as a pop-up.
    const printWindow = window.open("", "_blank");
    if (!printWindow) {
      button.disabled = false;
      button.textContent = original;
      showError(normalizeError("pdf_blocked", "The browser blocked the print view. Allow pop-ups for this site, then try again."));
      return;
    }
    try {
      const mod = await loadPDFModule();
      mod.exportReport({
        report: state.report,
        meta: state.meta,
        filename: state.file ? state.file.name : "patent-draft",
        versions: state.release ? state.release : null,
      }, { targetWindow: printWindow });
    } catch (error) {
      try { printWindow.close(); } catch (closeError) { /* already gone */ }
      showError(normalizeError("pdf_unavailable", "The PDF export package could not be loaded. Reconnect once to cache it, then try again.", String(error && error.message || error)));
    } finally {
      button.disabled = false;
      button.textContent = original;
    }
  }

  /* ------------------------------------------------------------------ */
  /* Wiring                                                              */
  /* ------------------------------------------------------------------ */

  function bindUI() {
    const input = $("file-input");
    $("browse-button").addEventListener("click", () => input.click());
    input.addEventListener("change", () => selectFile(input.files && input.files[0]));

    const dropzone = $("dropzone");
    for (const type of ["dragenter", "dragover"]) {
      dropzone.addEventListener(type, (event) => {
        event.preventDefault();
        dropzone.dataset.state = "dragover";
      });
    }
    for (const type of ["dragleave", "drop"]) {
      dropzone.addEventListener(type, (event) => {
        event.preventDefault();
        dropzone.dataset.state = state.file ? "filled" : "idle";
      });
    }
    dropzone.addEventListener("drop", (event) => {
      const files = event.dataTransfer && event.dataTransfer.files;
      if (files && files[0]) selectFile(files[0]);
    });

    $("analyze-form").addEventListener("submit", (event) => {
      event.preventDefault();
      runAnalysis();
    });
    $("cancel-button").addEventListener("click", () => {
      if (core.cancel()) {
        setBusy(false);
        showError(normalizeError("cancelled", "Analysis cancelled. The analyzer was restarted and is ready."));
      }
    });
    $("error-dismiss").addEventListener("click", hideError);
    $("pdf-button").addEventListener("click", exportPDF);

    for (const button of document.querySelectorAll(".filter")) {
      button.addEventListener("click", () => {
        state.filter = button.dataset.filter;
        for (const other of document.querySelectorAll(".filter")) {
          other.setAttribute("aria-pressed", String(other === button));
        }
        renderChecks();
      });
    }

    $("update-button").addEventListener("click", async () => {
      const reg = await navigator.serviceWorker.getRegistration();
      if (reg && reg.waiting) {
        reg.waiting.postMessage({ type: "SKIP_WAITING" });
        // controllerchange normally reloads; the timer covers browsers that
        // do not fire it for skipWaiting, so the switch is never a no-op.
        setTimeout(() => location.reload(), 1500);
      } else {
        location.reload();
      }
    });
  }

  async function boot() {
    bindUI();
    watchNetwork();
    try {
      state.release = await loadRelease();
    } catch (error) {
      showError(normalizeError("release_unavailable", "The app manifest could not be loaded. Reconnect once to finish installing, then reload.", String(error && error.message || error)));
      return;
    }
    renderVersions();
    registerServiceWorker();

    core = new CoreWorker({
      coreUrl: artifactURL(state.release.core),
      wasmExecUrl: state.release.core.wasmExec,
      coreSha256: state.release.core.sha256,
      coreVersion: state.release.core.version,
      maxInputBytes: MAX_INPUT_BYTES,
      timeoutMs: ANALYSIS_TIMEOUT_MS,
    });
    core.start().catch((error) => {
      showError(serializeError(error));
    });
  }

  // Small, documented automation surface: used by the offline/bench harnesses.
  window.PatentLint = {
    analyze: async (bytes, filename, jurisdiction) => {
      if (!core) throw new Error("not booted");
      const copy = bytes instanceof ArrayBuffer ? bytes : bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength);
      const env = await core.analyze(copy, filename, jurisdiction || state.detectedJurisdiction || "US");
      if (env && env.meta) core.lastHeapBytes = (performance.memory && performance.memory.usedJSHeapSize) || core.lastHeapBytes;
      return env;
    },
    lastReport: () => state.report,
    // Optional Python reference comparison. Loads /dualrun.js on demand so the
    // default path keeps zero third-party runtime; see docs/dual-run.md.
    dualRun: async (options) => {
      const opts = options || {};
      const goReport = opts.goReport || state.report;
      const bytes = opts.bytes || (state.fileBuffer ? state.fileBuffer.slice(0) : null);
      if (!goReport || !bytes) {
        return { ok: false, error: { code: "go_report_missing", message: "Analyze a document first." } };
      }
      const mod = await import("/dualrun.js");
      return mod.run(Object.assign({}, opts, {
        goReport,
        bytes,
        filename: opts.filename || (state.file ? state.file.name : ""),
        jurisdiction: opts.jurisdiction || (state.meta && state.meta.jurisdiction) || state.detectedJurisdiction || "US",
      }));
    },
    // The Pyodide-free tail of the dual run (hash + compare). The browser
    // regression harness uses it with a stub Python output so the string-hash
    // path is exercised even when Pyodide/wheel are unavailable.
    dualRunCompare: async (goReport, pythonText, whitelist) => {
      const mod = await import("/dualrun.js");
      const report = goReport || state.report;
      if (!report) return { ok: false, error: { code: "go_report_missing", message: "Analyze a document first." } };
      return { ok: true, ...(await mod.compareReports(report, pythonText, whitelist || [])) };
    },
    state: () => ({
      ready: !!core && !!core.build,
      build: core ? core.build : "",
      initMs: core && core.initInfo ? core.initInfo.initMs : null,
      initHeapBytes: core && core.initInfo ? core.initInfo.heapBytes : 0,
      release: state.release,
      busy: state.busy,
    }),
    errors: { normalizeError },
  };

  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", boot, { once: true });
  } else {
    boot();
  }
})();
