/* Web Worker: hosts the Go/WASM analysis core.
   Protocol (main thread -> worker)
     {type:"init", coreUrl, wasmExecUrl, coreSha256, coreVersion, timeoutMs}
     {type:"analyze", id, bytes: ArrayBuffer, filename, jurisdiction}
   Worker -> main thread
     {type:"ready", build, version, initMs, heapBytes}
     {type:"init-error", error}
     {type:"progress", id, stage}
     {type:"result", id, envelope}
     {type:"internal-error", id, error}
   Cancellation is a main-thread decision: it terminates this worker and starts
   a fresh one, which is the only way to stop synchronous WASM work. */
"use strict";

let analyzeFn = null;
let build = "";
let initInfo = null;

self.addEventListener("message", (event) => {
  const msg = event.data || {};
  if (msg.type === "init") {
    init(msg).catch((error) => {
      self.postMessage({ type: "init-error", error: toError(error, "worker_init_failed", "The analyzer could not start.") });
    });
    return;
  }
  if (msg.type === "analyze") {
    handleAnalyze(msg);
  }
});

async function init(config) {
  if (analyzeFn) {
    self.postMessage(Object.assign({ type: "ready" }, initInfo));
    return;
  }
  const started = performance.now();
  build = config.coreVersion || "";

  try {
    importScripts(config.wasmExecUrl);
  } catch (error) {
    throw makeError("worker_init_failed", "The WebAssembly runtime could not be loaded. Reconnect once to finish installing.", String(error));
  }
  if (typeof Go !== "function") {
    throw makeError("worker_init_failed", "The WebAssembly runtime is missing its Go bridge.");
  }

  let bytes;
  try {
    const response = await fetch(config.coreUrl);
    if (!response.ok) throw new Error("HTTP " + response.status);
    bytes = await response.arrayBuffer();
  } catch (error) {
    throw makeError("core_unavailable", "The analysis package is not cached yet. Connect once to finish installing, then reload.", String(error));
  }

  if (config.coreSha256) {
    const digest = await sha256Hex(bytes);
    if (digest !== config.coreSha256.toLowerCase()) {
      throw makeError("integrity_error", "The analysis package failed its integrity check, so it was not run. Reload to fetch a clean copy.",
        "expected " + config.coreSha256.slice(0, 12) + "…, got " + digest.slice(0, 12) + "…");
    }
  }

  const go = new Go();
  let instance;
  try {
    ({ instance } = await WebAssembly.instantiate(bytes, go.importObject));
  } catch (error) {
    throw makeError("worker_init_failed", "The analysis package could not be instantiated in this browser.", String(error));
  }

  go.run(instance); // runs until the page closes; do not await
  const deadline = performance.now() + 10000;
  while (!analyzeFn && performance.now() < deadline) {
    if (typeof self.patentlintAnalyze === "function") {
      analyzeFn = self.patentlintAnalyze;
      break;
    }
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
  if (!analyzeFn) {
    throw makeError("worker_init_failed", "The analysis core did not finish booting.");
  }
  if (!build) build = self.patentlintBuild || "";

  initInfo = {
    build: self.patentlintBuild || build,
    version: config.coreVersion || "",
    initMs: Math.round(performance.now() - started),
    heapBytes: heap(),
  };
  self.postMessage(Object.assign({ type: "ready" }, initInfo));
}

function handleAnalyze(msg) {
  if (!analyzeFn) {
    self.postMessage({
      type: "result",
      id: msg.id,
      envelope: { ok: false, error: makeError("worker_init_failed", "The analyzer is not ready.") },
    });
    return;
  }
  self.postMessage({ type: "progress", id: msg.id, stage: "analysis" });
  const started = performance.now();
  let envelope;
  try {
    const text = analyzeFn(new Uint8Array(msg.bytes), String(msg.filename || ""), String(msg.jurisdiction || ""));
    envelope = JSON.parse(text);
  } catch (error) {
    self.postMessage({ type: "internal-error", id: msg.id, error: makeError("internal_error", "The analyzer crashed and was restarted. Try the document again.", String(error && error.message || error)) });
    return;
  }
  envelope.meta = envelope.meta || {};
  envelope.meta.workerElapsedMs = Math.round(performance.now() - started);
  envelope.meta.heapBytes = heap();
  self.postMessage({ type: "result", id: msg.id, envelope });
}

function heap() {
  try {
    return (performance.memory && performance.memory.usedJSHeapSize) || 0;
  } catch (error) {
    return 0;
  }
}

async function sha256Hex(buffer) {
  const digest = await crypto.subtle.digest("SHA-256", buffer);
  return Array.from(new Uint8Array(digest)).map((b) => b.toString(16).padStart(2, "0")).join("");
}

function makeError(code, message, detail) {
  const error = { code, message };
  if (detail) error.details = { detail: String(detail) };
  return error;
}

function toError(error, fallbackCode, fallbackMessage) {
  if (error && error.code) return error;
  return makeError(fallbackCode, fallbackMessage, String(error && error.message || error));
}
