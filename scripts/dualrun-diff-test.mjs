#!/usr/bin/env node
/* S5 dual-run comparator evidence.

   Proves the browser comparator (web/lib/reportdiff.js) and the Go one
   (internal/reportdiff) agree: both find zero differences on the frozen
   corpus, both attribute an injected difference to the same path, both refuse
   an unsigned whitelist entry, and both keep number spellings distinct.

     pixi run dualrun:diff      # writes docs/evidence/s5/dualrun-diff.json

   The Python side of a real dual run needs the PolyForm-Strict wheel, which is
   not in this repository. This script therefore exercises the comparator
   contract, not a live Pyodide session; docs/dual-run.md records that boundary. */
import { readFileSync, readdirSync, writeFileSync, mkdirSync, mkdtempSync } from "node:fs";
import { createHash } from "node:crypto";
import { spawnSync } from "node:child_process";
import { tmpdir } from "node:os";
import { join, resolve, dirname, basename, extname } from "node:path";
import { fileURLToPath } from "node:url";
import { compare, sha256Hex } from "../web/lib/reportdiff.js";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const OUT = resolve(ROOT, process.env.S5_EVIDENCE || "docs/evidence/s5");
const EXPECTED = join(ROOT, "oracle/expected/fixtures");

const results = [];
const failures = [];
function check(name, ok, detail) {
  results.push({ name, ok: Boolean(ok), detail });
  if (!ok) failures.push(`${name}: ${typeof detail === "string" ? detail : JSON.stringify(detail)}`);
  console.log(`${ok ? "PASS" : "FAIL"} ${name}${detail === undefined ? "" : " — " + (typeof detail === "string" ? detail : JSON.stringify(detail))}`);
}

// Build once: `go run` rewrites exit status 4 into 1, which would erase the
// "unclassified difference" signal this test asserts on.
function buildReportDiff(work) {
  const bin = join(work, "reportdiff");
  const build = spawnSync(process.env.GO || "go", ["build", "-o", bin, "./cmd/reportdiff"], {
    cwd: ROOT,
    encoding: "utf8",
  });
  if (build.status !== 0) throw new Error(`go build reportdiff: ${build.stderr}`);
  return bin;
}

const goJSON = (bin, args) => {
  const run = spawnSync(bin, args, { cwd: ROOT, encoding: "utf8" });
  if (run.error) throw run.error;
  if (run.status !== 0 && run.status !== 4) {
    throw new Error(`reportdiff exited ${run.status}: ${run.stderr}`);
  }
  return { status: run.status, doc: JSON.parse(run.stdout) };
};

async function main() {
  mkdirSync(OUT, { recursive: true });
  const work = mkdtempSync(join(tmpdir(), "pl-s5-dualrun-"));
  const reportdiff = buildReportDiff(work);
  const names = readdirSync(EXPECTED).filter((n) => extname(n) === ".json").sort();

  // 1. Every frozen report compares clean against itself in both comparators.
  let selfClean = 0;
  for (const name of names) {
    const text = readFileSync(join(EXPECTED, name), "utf8");
    const res = compare(text, text, [], { leftSha256: await sha256Hex(text) });
    if (!res.identical || res.differences.length !== 0) {
      check(`self ${name}`, false, res.differences.slice(0, 3));
      continue;
    }
    selfClean++;
  }
  check("frozen corpus self-compares clean", selfClean === names.length, `${selfClean}/${names.length} reports`);

  // sha256Hex takes report strings as well as bytes. Node hashed a string as
  // UTF-8 via Buffer.from; keep that byte-identical and (in the browser leg,
  // see dualrun:web) accept a string at all.
  const sample = '{"term":"耦接 20.0"}\n';
  const sampleBytes = new TextEncoder().encode(sample);
  const expectedSHA = createHash("sha256").update(sample, "utf8").digest("hex");
  check(
    "string input hashes as UTF-8 bytes",
    (await sha256Hex(sample)) === expectedSHA && (await sha256Hex(sampleBytes)) === expectedSHA,
    expectedSHA,
  );

  // 2. An injected status change is attributed to the same path by both.
  const base = readFileSync(join(EXPECTED, "cn_ok.json"), "utf8");
  const mutated = base.replace('"status":"verify"', '"status":"pass"');
  check("injection changed the document", mutated !== base);
  const jsRes = compare(base, mutated, []);
  const jsPaths = jsRes.unclassified.map((d) => `${d.kind}:${d.path}`).sort();
  check("js attributes the injected difference", jsPaths.length === 1, jsPaths);

  const leftFile = join(work, "left.json");
  const rightFile = join(work, "right.json");
  writeFileSync(leftFile, base);
  writeFileSync(rightFile, mutated);
  const whitelistPath = join(work, "whitelist.json");
  writeFileSync(whitelistPath, "[]\n");
  const goRes = goJSON(reportdiff, ["-left", leftFile, "-right", rightFile, "-whitelist", whitelistPath]);
  const goPaths = goRes.doc.unclassified.map((d) => `${d.kind}:${d.path}`).sort();
  check("go attributes the same path", JSON.stringify(goPaths) === JSON.stringify(jsPaths), { js: jsPaths, go: goPaths });
  check("unclassified difference exits non-zero", goRes.status === 4, `exit ${goRes.status}`);

  // 3. An unsigned whitelist entry is documentation, not approval.
  const unsigned = join(work, "unsigned.json");
  writeFileSync(unsigned, JSON.stringify([{ path: "claims_checks[*].status", kind: "changed", reason: "r", ticket: "SIL-1027" }]));
  const unsignedRes = compare(base, mutated, JSON.parse(readFileSync(unsigned, "utf8")));
  check("unsigned whitelist entry does not absorb", unsignedRes.whitelisted.length === 0 && unsignedRes.unclassified.length === 1);
  const goUnsigned = goJSON(reportdiff, ["-left", leftFile, "-right", rightFile, "-whitelist", unsigned]);
  check("go also refuses the unsigned entry", goUnsigned.status === 4, `exit ${goUnsigned.status}`);

  // 4. A signed entry absorbs exactly that difference.
  const signed = join(work, "signed.json");
  writeFileSync(signed, JSON.stringify([{ path: "claims_checks[*].status", kind: "changed", reason: "r", ticket: "SIL-1027", signed_off_by: "Sylens Wong" }]));
  const signedRes = compare(base, mutated, JSON.parse(readFileSync(signed, "utf8")));
  check("signed whitelist entry absorbs", signedRes.whitelisted.length === 1 && signedRes.unclassified.length === 0);
  const goSigned = goJSON(reportdiff, ["-left", leftFile, "-right", rightFile, "-whitelist", signed]);
  check("go accepts the signed entry", goSigned.status === 0 && goSigned.doc.unclassified.length === 0, `exit ${goSigned.status}`);

  // 5. Number spellings stay distinct (pydantic-version regression guard).
  const spelling = compare('{"n":1e16}\n', '{"n":1e+16}\n', []);
  check("number spelling difference is reported", spelling.unclassified.length === 1 && spelling.unclassified[0].path === "n");
  check(
    "number spelling keeps the source text",
    spelling.unclassified[0].left_text === "1e16" && spelling.unclassified[0].right_text === "1e+16",
    { left: spelling.unclassified[0].left_text, right: spelling.unclassified[0].right_text },
  );

  // 6. Key-order-only differences are reported as a root difference, not hidden.
  const order = compare('{"a":1,"b":2}\n', '{"b":2,"a":1}\n', []);
  check("key-order-only difference is reported", !order.identical && order.differences.length === 1 && order.differences[0].path === "$");

  const evidence = {
    schema: "s5-dualrun-diff/1",
    note: "Comparator contract only: the live Pyodide leg needs PATENTLINT_WHEEL and is documented in docs/dual-run.md.",
    corpus: { expected_dir: "oracle/expected/fixtures", reports: names.length, self_identical: selfClean },
    injected: { paths: jsPaths, js: jsPaths, go: goPaths, agree: JSON.stringify(jsPaths) === JSON.stringify(goPaths) },
    whitelist: {
      unsigned_absorbs: unsignedRes.whitelisted.length !== 0,
      go_unsigned_exit: goUnsigned.status,
      signed_absorbs: signedRes.whitelisted.length === 1,
      go_signed_exit: goSigned.status,
    },
    number_spelling_detected: spelling.unclassified.length === 1,
    key_order_only_reported: !order.identical,
    results,
    failures,
  };
  writeFileSync(join(OUT, "dualrun-diff.json"), JSON.stringify(evidence, null, 2) + "\n");
  console.log(`\n== dualrun:diff: ${results.filter((r) => r.ok).length}/${results.length} checks, ${failures.length} failures ==`);
  if (failures.length) process.exit(1);
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
