#!/usr/bin/env node
/* Host-side check of the *built* WASM core: it proves cmd/pwa's exports work
   and that every frozen fixture still produces the oracle bytes through the
   browser envelope. Implemented Go tests cover the API; this covers the
   GOOS=js build, wasm_exec.js and the postMessage-sized JSON.

   pixi run web:wasm-check
*/
import { readFileSync, existsSync } from "node:fs";
import { createHash } from "node:crypto";
import { isDeepStrictEqual } from "node:util";
import { createRequire } from "node:module";
import { resolve, dirname } from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const require = createRequire(import.meta.url);

const release = JSON.parse(readFileSync(resolve(ROOT, "web/release.json"), "utf8"));
const wasmPath = resolve(ROOT, "web" + release.core.url);
const execPath = resolve(ROOT, "web" + release.core.wasmExec);
if (!existsSync(wasmPath)) {
  console.error(`missing ${wasmPath}; run \`pixi run web:build\` first`);
  process.exit(2);
}

require(execPath);
globalThis.patentlintAnalyze = undefined;

const go = new Go();
const { instance } = await WebAssembly.instantiate(readFileSync(wasmPath), go.importObject);
go.run(instance);

const deadline = Date.now() + 15000;
while (typeof globalThis.patentlintAnalyze !== "function" && Date.now() < deadline) {
  await new Promise((r) => setTimeout(r, 20));
}
if (typeof globalThis.patentlintAnalyze !== "function") {
  console.error("core did not export patentlintAnalyze");
  process.exit(1);
}

const index = JSON.parse(readFileSync(resolve(ROOT, "oracle/expected/case_index.json"), "utf8"));
let pass = 0, fail = 0;
for (const fixture of index.fixtures) {
  if (fixture.outcome !== "report") continue;
  const input = readFileSync(resolve(ROOT, "oracle/fixtures", fixture.fixture));
  const expected = readFileSync(resolve(ROOT, "oracle/expected/fixtures", fixture.fixture.replace(/\.[^.]+$/, ".json")));
  const envelope = JSON.parse(globalThis.patentlintAnalyze(new Uint8Array(input), fixture.fixture, fixture.jurisdiction));
  if (!envelope.ok) {
    console.log(`FAIL ${fixture.fixture}: ${envelope.error.code} ${envelope.error.message}`);
    fail++;
    continue;
  }
  const expectedHash = createHash("sha256").update(expected).digest("hex");
  const objectMatches = isDeepStrictEqual(envelope.report, JSON.parse(expected.toString("utf8")));
  if (envelope.meta.reportSha256 !== expectedHash || !objectMatches) {
    console.log(`FAIL ${fixture.fixture}: report differs (sha ${envelope.meta.reportSha256.slice(0, 12)} vs ${expectedHash.slice(0, 12)}, object ${objectMatches})`);
    fail++;
    continue;
  }
  pass++;
}

const errorCases = [
  ["empty", new Uint8Array([]), "draft.docx", "US", "empty_file"],
  ["pdf", new TextEncoder().encode("%PDF-1.7"), "draft.docx", "US", "pdf_not_docx"],
  ["jurisdiction", new TextEncoder().encode("x"), "draft.docx", "XX", "unknown_jurisdiction"],
];
for (const [name, bytes, file, jur, want] of errorCases) {
  const envelope = JSON.parse(globalThis.patentlintAnalyze(bytes, file, jur));
  if (envelope.ok || envelope.error.code !== want) {
    console.log(`FAIL error ${name}: ${JSON.stringify(envelope.error)} != ${want}`);
    fail++;
  } else {
    pass++;
  }
}

// Determinism: three runs of cn_ok must be byte-identical.
const cn = readFileSync(resolve(ROOT, "oracle/fixtures/cn_ok.docx"));
const runs = [0, 1, 2].map(() => JSON.parse(globalThis.patentlintAnalyze(new Uint8Array(cn), "cn_ok.docx", "CN")));
const stable = (r) => JSON.stringify({ report: r.report, sha: r.meta.reportSha256 });
if (!runs.every((r) => stable(r) === stable(runs[0]))) {
  console.log("FAIL determinism: three runs differ");
  fail++;
} else {
  pass++;
}

console.log(`== web:wasm-check: ${pass} passed, ${fail} failed ==`);
console.log(`core ${release.core.version} · ${release.core.bytes} B raw · ${release.core.gzipBytes} B gzip · build ${runs[0].meta.build}`);
process.exit(fail === 0 ? 0 : 1);
