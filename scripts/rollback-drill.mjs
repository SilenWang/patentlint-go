#!/usr/bin/env node
/* S5 incident-drill evidence.

   Runs the two automated incident scenarios end to end and records their
   verdicts in one file:

     1. a broken release must not take over; the previous release keeps
        serving offline (scripts/web-update-check.mjs);
     2. the analysis core and the PDF package roll back independently, the
        previous triple survives the build-time prune, and the service-worker
        release id tracks the change (scripts/web-rollback-check.mjs).

     S5_VERSION=s4.0.0 pixi run web:build
     pixi run s5:drill          # writes docs/evidence/s5/rollback-drill.json

   Neither script mutates the working release.json; both work on temporary
   copies, so the check is safe to re-run before a release. */
import { readFileSync, mkdirSync, writeFileSync } from "node:fs";
import { spawnSync } from "node:child_process";
import { join, resolve, dirname } from "node:path";
import { fileURLToPath } from "node:url";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const OUT = resolve(ROOT, process.env.S5_EVIDENCE || "docs/evidence/s5");

const scenarios = [
  {
    id: "broken-release",
    script: "scripts/web-update-check.mjs",
    title: "A failed release does not activate; the previous release keeps working offline",
    expected: "7/7 PASS",
  },
  {
    id: "independent-rollback",
    script: "scripts/web-rollback-check.mjs",
    title: "Core and PDF roll back independently; both versions stay on disk; SW id tracks the pair",
    expected: "== web:rollback-check: ok ==",
  },
];

function run(script) {
  const started = Date.now();
  const result = spawnSync(process.execPath, [script], { cwd: ROOT, encoding: "utf8", timeout: 300_000 });
  const output = `${result.stdout || ""}${result.stderr || ""}`.trim();
  const lines = output.split("\n");
  return {
    status: result.status,
    ok: result.status === 0,
    elapsedMs: Date.now() - started,
    passes: lines.filter((l) => l.startsWith("PASS ")).length,
    failures: lines.filter((l) => l.startsWith("FAIL ")),
    head: lines.slice(0, 12),
    tail: lines.slice(-6),
  };
}

function main() {
  mkdirSync(OUT, { recursive: true });
  let release = null;
  try {
    release = JSON.parse(readFileSync(join(ROOT, "web/release.json"), "utf8"));
  } catch (error) {
    console.error("web/release.json is missing; run `pixi run web:build` first");
    process.exit(2);
  }

  const results = scenarios.map((scenario) => {
    console.log(`\n== ${scenario.id}: ${scenario.title}`);
    const result = run(scenario.script);
    console.log(result.ok ? "PASS" : "FAIL", scenario.script, `(${result.passes} PASS lines, ${result.elapsedMs} ms)`);
    return { ...scenario, ...result };
  });

  const shape = {
    app: release.app,
    id: release.id,
    core: release.core && release.core.version,
    pdf: release.pdf && release.pdf.version,
    previous: release.previous
      ? {
          app: release.previous.app,
          core: release.previous.core && release.previous.core.version,
          pdf: release.previous.pdf && release.previous.pdf.version,
        }
      : null,
  };

  const ok = results.every((r) => r.ok);
  const doc = {
    schema: "s5-rollback-drill/1",
    note: "Automated incident drill. Both scenarios run on temporary copies; the working release.json is not modified.",
    release: shape,
    scenarios: results.map(({ id, title, script, expected, status, ok: passed, elapsedMs, passes, failures, head, tail }) => ({
      id,
      title,
      script,
      expected,
      status,
      ok: passed,
      elapsedMs,
      passes,
      failures,
      head,
      tail,
    })),
    ok,
  };
  writeFileSync(join(OUT, "rollback-drill.json"), JSON.stringify(doc, null, 2) + "\n");
  console.log(`\nevidence: ${OUT}/rollback-drill.json`);
  if (!ok) process.exit(1);
}

main();
