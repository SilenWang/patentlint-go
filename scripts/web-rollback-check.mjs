#!/usr/bin/env node
/* Proves the two packages roll back independently.

   Copies two synthetic releases (a/b) into a temporary dist, builds
   release.json through scripts/web_release.py, then rolls one package back in
   two separate copies and checks the other package did not move. Also checks
   the previous release's files survive the build-time prune, which is what the
   service worker needs for offline rollback.

     pixi run web:rollback-check
*/
import { copyFileSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve, dirname } from "node:path";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const release = JSON.parse(readFileSync(join(ROOT, "web/release.json"), "utf8"));
const py = (args) => {
  const run = spawnSync(process.env.PYTHON || "python", ["scripts/web_release.py", ...args], { cwd: ROOT, encoding: "utf8" });
  if (run.status !== 0) throw new Error(`web_release.py ${args.join(" ")} failed:\n${run.stdout}\n${run.stderr}`);
  return run.stdout.trim();
};

const base = mkdtempSync(join(tmpdir(), "pl-rollback-"));
const dist = join(base, "dist");
mkdirSync(dist);
const failures = [];
const check = (name, ok, detail) => {
  console.log(`${ok ? "PASS" : "FAIL"} ${name}${detail ? " — " + detail : ""}`);
  if (!ok) failures.push(name);
};

try {
  // Two releases with identical bytes but distinct versions: enough to test
  // the manifest mechanics without rebuilding the 9.9 MB core twice.
  const copyRelease = (version) => {
    copyFileSync(join(ROOT, "web", release.core.url.replace(/^\//, "")), join(dist, `core-${version}.wasm`));
    copyFileSync(join(ROOT, "web", release.core.wasmExec.replace(/^\//, "")), join(dist, `wasm_exec-${version}.js`));
    copyFileSync(join(ROOT, "web", release.pdf.url.replace(/^\//, "")), join(dist, `pdf-report-${version}.js`));
  };
  const manifest = join(dist, "release.json");
  copyRelease("a");
  py(["new", "a", dist, manifest]);
  copyRelease("b");
  py(["new", "b", dist, manifest]);
  const b = JSON.parse(readFileSync(manifest, "utf8"));
  check("release b keeps a as previous", b.previous && b.previous.core.version === "a" && b.previous.pdf.version === "a", JSON.stringify(b.previous && b.previous.app));
  const files = readdirSync(dist).sort();
  check("build keeps both package versions on disk",
    ["core-a.wasm", "core-b.wasm", "pdf-report-a.js", "pdf-report-b.js", "wasm_exec-a.js", "wasm_exec-b.js"].every((name) => files.includes(name)),
    files.join(", "));

  // Copy 1: roll back the core only.
  const copyCore = join(base, "core.json");
  writeFileSync(copyCore, JSON.stringify(b, null, 2));
  py(["rollback", "core", copyCore]);
  const afterCore = JSON.parse(readFileSync(copyCore, "utf8"));
  check("core rollback moves core to a", afterCore.core.version === "a", afterCore.core.version);
  check("core rollback leaves pdf at b", afterCore.pdf.version === "b", afterCore.pdf.version);

  // Copy 2: roll back the pdf only.
  const copyPDF = join(base, "pdf.json");
  writeFileSync(copyPDF, JSON.stringify(b, null, 2));
  py(["rollback", "pdf", copyPDF]);
  const afterPDF = JSON.parse(readFileSync(copyPDF, "utf8"));
  check("pdf rollback moves pdf to a", afterPDF.pdf.version === "a", afterPDF.pdf.version);
  check("pdf rollback leaves core at b", afterPDF.core.version === "b", afterPDF.core.version);

  // The service worker release id must change when a package changes.
  const swCore = join(base, "sw-core.js");
  const swBase = join(base, "sw-base.js");
  py(["sw", manifest, "web/sw.template.js", swBase]);
  py(["sw", copyCore, "web/sw.template.js", swCore]);
  const id = (path) => (readFileSync(path, "utf8").match(/RELEASE_ID = "([^"]+)"/) || [])[1];
  check("service worker release id tracks package versions", id(swBase) !== id(swCore), `${id(swBase)} vs ${id(swCore)}`);
} finally {
  rmSync(base, { recursive: true, force: true });
}

if (failures.length) {
  console.error(`${failures.length} rollback check(s) failed`);
  process.exit(1);
}
console.log("== web:rollback-check: ok ==");
