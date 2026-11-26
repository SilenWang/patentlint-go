/* Optional dual-run view: Python (Pyodide) next to Go/WASM.

   This module is deliberately *not* part of the offline package. The PWA ships
   the Go/WASM core only; Pyodide is a ~10 MB runtime and PatentLint's Python
   wheel is PolyForm-Strict, so neither may be bundled or cached. The view is
   opt-in, loads Pyodide from a URL the user supplies, and takes the wheel from
   a local file picker (or a URL the user supplies). Nothing is uploaded.

   What it answers: "for this document, does the Python reference produce the
   same normalised report as the Go core, and if not, in which field?" The
   comparison itself is semantic (parsed JSON trees via ./lib/reportdiff.js);
   byte identity against the frozen oracle belongs to `pixi run analyze:diff`
   and `pixi run s5:regression`, which do not need a browser.

   Failure codes are structured so the UI and tests agree:
     pyodide_not_configured     no Pyodide URL and no wheel
     pyodide_load_failed        script/lookup failed (offline, blocked CDN)
     python_wheel_missing       no wheel file/URL provided
     python_wheel_install_failed
     python_dependency_failed   pydantic/python-docx pins unavailable in Pyodide
     python_analysis_failed     the reference raised on this document
     go_report_missing          no Go report to compare against
*/
import { compare, sha256Hex } from "./lib/reportdiff.js";

const PYTHON_SETUP = `
import json

def __pl_dualrun(blob_path, filename, jurisdiction):
    from patentlint.models import Jurisdiction
    from patentlint.pipeline import analyze_bytes
    with open(blob_path, "rb") as fh:
        raw = fh.read()
    result = analyze_bytes(raw, filename, jurisdiction=Jurisdiction(jurisdiction))
    report = result.to_report_data()
    return report.model_dump_json() + "\\n"
`;

const DEFAULT_DEPENDENCIES = [
  "pydantic==2.10.5",
  "python-docx==1.2.0",
  "snowballstemmer==2.2.0",
  "click>=8.1,<9",
];

const state = {
  pyodide: null,
  indexURL: "",
  wheelKey: "",
  dependencyKey: "",
  installedDeps: null,
};

function fail(code, message, details) {
  return { ok: false, error: { code, message, details } };
}

function loadScript(src) {
  return new Promise((resolve, reject) => {
    const existing = document.querySelector(`script[data-dualrun="${src}"]`);
    if (existing) {
      if (existing.dataset.loaded === "1") resolve();
      else {
        existing.addEventListener("load", () => resolve(), { once: true });
        existing.addEventListener("error", () => reject(new Error("script error")), { once: true });
      }
      return;
    }
    const script = document.createElement("script");
    script.src = src;
    script.dataset.dualrun = src;
    script.addEventListener("load", () => {
      script.dataset.loaded = "1";
      resolve();
    }, { once: true });
    script.addEventListener("error", () => reject(new Error("script error")), { once: true });
    document.head.appendChild(script);
  });
}

async function ensurePyodide(indexURL) {
  if (state.pyodide && state.indexURL === indexURL) return state.pyodide;
  await loadScript(indexURL.replace(/\/?$/, "/") + "pyodide.js");
  if (typeof globalThis.loadPyodide !== "function") {
    throw Object.assign(new Error("loadPyodide is missing"), { code: "pyodide_load_failed" });
  }
  state.pyodide = await globalThis.loadPyodide({ indexURL });
  state.indexURL = indexURL;
  return state.pyodide;
}

async function readWheel(options) {
  if (options.wheelBytes) {
    const bytes = options.wheelBytes instanceof Uint8Array
      ? options.wheelBytes
      : new Uint8Array(options.wheelBytes);
    return { bytes, name: options.wheelName || "patentlint.whl" };
  }
  if (options.wheelUrl) {
    const response = await fetch(options.wheelUrl);
    if (!response.ok) throw Object.assign(new Error(`wheel HTTP ${response.status}`), { code: "python_wheel_missing" });
    return { bytes: new Uint8Array(await response.arrayBuffer()), name: options.wheelName || "patentlint.whl" };
  }
  throw Object.assign(new Error("no wheel provided"), { code: "python_wheel_missing" });
}

async function installWheel(pyodide, wheel, dependencies) {
  const key = await sha256Hex(wheel.bytes);
  if (state.installedDeps && state.wheelKey === key) return key;
  await pyodide.loadPackage("micropip");
  const micropip = pyodide.pyimport("micropip");
  const depKey = dependencies.join("|");
  if (state.dependencyKey !== depKey) {
    try {
      await micropip.install(dependencies);
    } catch (error) {
      throw Object.assign(new Error(String(error && error.message || error)), { code: "python_dependency_failed" });
    }
    state.dependencyKey = depKey;
  }
  const path = "/tmp/" + wheel.name;
  pyodide.FS.writeFile(path, wheel.bytes);
  try {
    await micropip.install("emfs:" + path);
  } catch (error) {
    throw Object.assign(new Error(String(error && error.message || error)), { code: "python_wheel_install_failed" });
  }
  state.wheelKey = key;
  state.installedDeps = true;
  return key;
}

async function runPython(pyodide, bytes, filename, jurisdiction) {
  const path = "/tmp/patentlint-dualrun-input.bin";
  pyodide.FS.writeFile(path, new Uint8Array(bytes));
  if (!pyodide.globals.get("__pl_dualrun")) pyodide.runPython(PYTHON_SETUP);
  const fn = pyodide.globals.get("__pl_dualrun");
  try {
    const text = fn(path, filename, jurisdiction);
    return String(text);
  } finally {
    if (fn && typeof fn.destroy === "function") fn.destroy();
    try {
      pyodide.FS.unlink(path);
    } catch (error) {
      /* already gone */
    }
  }
}

/**
 * Run the reference implementation in Pyodide and compare it with a Go report.
 * @param {{goReport: object, bytes: ArrayBuffer|Uint8Array, filename: string,
 *          jurisdiction: string, pyodideIndexURL?: string, wheelBytes?: ArrayBuffer,
 *          wheelUrl?: string, wheelName?: string, dependencies?: string[],
 *          whitelist?: Array}} options
 */
export async function run(options) {
  if (!options || !options.goReport) return fail("go_report_missing", "Analyze a document with the local core first.");
  const indexURL = String(options.pyodideIndexURL || "").trim();
  const hasWheel = !!(options.wheelBytes || options.wheelUrl);
  if (!indexURL || !hasWheel) {
    return fail("pyodide_not_configured",
      "Dual-run needs a Pyodide URL and PatentLint's own wheel. Neither ships with this app; see docs/dual-run.md.",
      { pyodideIndexURL: indexURL || null, wheel: hasWheel });
  }
  const started = performance.now();
  try {
    const pyodide = await ensurePyodide(indexURL);
    const wheel = await readWheel(options);
    const wheelSha = await installWheel(pyodide, wheel, options.dependencies || DEFAULT_DEPENDENCIES);
    let pythonText;
    try {
      pythonText = await runPython(pyodide, options.bytes, options.filename, options.jurisdiction);
    } catch (error) {
      return fail("python_analysis_failed", "The Python reference raised on this document.", {
        detail: String(error && error.message || error),
      });
    }
    // Both sides go through the same JSON text shape: the Go envelope carries
    // the decoded report, the Python side a normalized string.
    const goText = JSON.stringify(options.goReport) + "\n";
    const leftSha = await sha256Hex(goText);
    const rightSha = await sha256Hex(pythonText);
    const result = compare(goText, pythonText, options.whitelist || [], {
      leftSha256: leftSha,
      rightSha256: rightSha,
    });
    return {
      ok: true,
      identical: result.identical,
      byteIdentical: leftSha === rightSha,
      left_sha256: leftSha,
      right_sha256: rightSha,
      differences: result.differences,
      whitelisted: result.whitelisted,
      unclassified: result.unclassified,
      elapsedMs: Math.round(performance.now() - started),
      python: {
        pyodide: pyodide.version || "",
        wheelSha256: wheelSha,
        wheelName: wheel.name,
      },
    };
  } catch (error) {
    const code = (error && error.code) || "pyodide_load_failed";
    return fail(code, String(error && error.message || error), {});
  }
}

/** Unload Pyodide state; used by tests and by the UI's "release" button. */
export function reset() {
  state.pyodide = null;
  state.indexURL = "";
  state.wheelKey = "";
  state.dependencyKey = "";
  state.installedDeps = null;
}

export function status() {
  return { loaded: !!state.pyodide, indexURL: state.indexURL, wheelKey: state.wheelKey };
}

/* ------------------------------------------------------------------ */
/* Opt-in UI                                                           */
/* ------------------------------------------------------------------ */

const MAX_ROWS = 60;

function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

function short(value) {
  if (value === undefined) return "";
  const text = typeof value === "string" ? value : JSON.stringify(value);
  if (text === undefined) return "";
  return text.length > 120 ? text.slice(0, 117) + "…" : text;
}

function showError(error) {
  const box = document.getElementById("dualrun-error");
  if (!box) return;
  document.getElementById("dualrun-error-title").textContent = "The comparison could not run";
  document.getElementById("dualrun-error-body").textContent = (error && error.message) || "Unknown error.";
  document.getElementById("dualrun-error-code").textContent = error && error.code ? "code: " + error.code : "";
  box.hidden = false;
}

function hideError() {
  const box = document.getElementById("dualrun-error");
  if (box) box.hidden = true;
}

function renderResult(result) {
  const output = document.getElementById("dualrun-output");
  const summary = document.getElementById("dualrun-summary");
  const table = document.getElementById("dualrun-table");
  const none = document.getElementById("dualrun-none");
  output.hidden = false;
  table.hidden = true;
  none.hidden = true;
  const diffs = result.differences || [];
  if (result.identical) {
    summary.textContent = `Identical (${result.elapsedMs} ms). Both implementations produced the same report.`;
    none.hidden = false;
  } else {
    summary.textContent =
      `${diffs.length} field difference${diffs.length === 1 ? "" : "s"}: ` +
      `${(result.whitelisted || []).length} whitelisted, ${(result.unclassified || []).length} unclassified ` +
      `(${result.elapsedMs} ms).`;
    const body = table.querySelector("tbody");
    body.replaceChildren();
    for (const diff of diffs.slice(0, MAX_ROWS)) {
      const row = document.createElement("tr");
      const whitelisted = (result.whitelisted || []).some((d) => d.path === diff.path && d.kind === diff.kind);
      row.append(
        el("td", "mono", diff.path),
        el("td", "", diff.kind),
        el("td", "mono", short(diff.left)),
        el("td", "mono", short(diff.right)),
        el("td", whitelisted ? "chip chip-pass" : "chip chip-review", whitelisted ? "signed" : "unclassified"),
      );
      body.append(row);
    }
    table.hidden = false;
    if (diffs.length > MAX_ROWS) summary.textContent += ` Showing the first ${MAX_ROWS}; download the JSON for all.`;
  }
  document.getElementById("dualrun-download").onclick = () => {
    const blob = new Blob([JSON.stringify(result, null, 2) + "\n"], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = url;
    link.download = "patentlint-dualrun.json";
    link.click();
    setTimeout(() => URL.revokeObjectURL(url), 5000);
  };
}

function bindUI() {
  const panel = document.getElementById("dualrun-panel");
  if (!panel) return;
  panel.hidden = false;
  const enable = document.getElementById("dualrun-enable");
  const fields = document.getElementById("dualrun-fields");
  const url = document.getElementById("dualrun-pyodide-url");
  const wheel = document.getElementById("dualrun-wheel");
  const wheelButton = document.getElementById("dualrun-wheel-button");
  const wheelNote = document.getElementById("dualrun-wheel-note");
  const runButton = document.getElementById("dualrun-run");
  const status = document.getElementById("dualrun-status");
  const statusText = document.getElementById("dualrun-status-text");
  let wheelBytes = null;
  let wheelName = "";

  const sync = () => {
    fields.hidden = !enable.checked;
    runButton.disabled = !enable.checked || !wheelBytes || !url.value.trim();
  };
  const setStatus = (text) => {
    status.hidden = !text;
    if (text) statusText.textContent = text;
  };

  enable.addEventListener("change", () => {
    sync();
    setStatus("");
  });
  url.addEventListener("input", sync);
  wheelButton.addEventListener("click", () => wheel.click());
  wheel.addEventListener("change", async () => {
    const file = wheel.files && wheel.files[0];
    wheelBytes = null;
    wheelName = "";
    if (file) {
      wheelBytes = new Uint8Array(await file.arrayBuffer());
      wheelName = file.name;
      wheelNote.textContent = `${file.name} · ${Math.round(file.size / 1024)} KiB · read locally`;
    } else {
      wheelNote.textContent = "Not bundled: PolyForm-Strict. Read from disk, never uploaded.";
    }
    sync();
  });

  document.getElementById("dualrun-error-dismiss").addEventListener("click", hideError);

  runButton.addEventListener("click", async () => {
    hideError();
    document.getElementById("dualrun-output").hidden = true;
    setStatus("Loading Pyodide and installing the wheel (first run can take a minute)…");
    try {
      const result = await window.PatentLint.dualRun({
        pyodideIndexURL: url.value.trim(),
        wheelBytes,
        wheelName,
      });
      setStatus("");
      if (!result.ok) {
        showError(result.error);
        return;
      }
      renderResult(result);
    } catch (error) {
      setStatus("");
      showError(error && error.code ? error : { code: "dualrun_failed", message: String(error && error.message || error) });
    }
  });

  sync();
}

if (document.readyState === "loading") {
  document.addEventListener("DOMContentLoaded", bindUI, { once: true });
} else {
  bindUI();
}
