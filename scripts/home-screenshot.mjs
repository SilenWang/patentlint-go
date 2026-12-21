#!/usr/bin/env node
/* Capture the README screenshot of the built home page.

   Runs headless Chrome over the DevTools Protocol through the same client the
   evidence scripts use (no npm dependencies):

     pixi run web:build
     pixi run web:screenshot            # writes docs/screenshot-home.png

   The image is a 1280x860 CSS-pixel viewport at deviceScaleFactor 2, so the
   PNG stays sharp on retina displays while the layout is the desktop one a
   first-time visitor sees. */
import { mkdirSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { launch, sleep } from "./lib/cdp.mjs";
import { startServer } from "./lib/server.mjs";

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const OUT = resolve(ROOT, process.env.HOME_SHOT || "docs/screenshot-home.png");
const VIEWPORT = { width: 1280, height: 860, deviceScaleFactor: 2, mobile: false };

async function main() {
  mkdirSync(dirname(OUT), { recursive: true });
  const server = await startServer(join(ROOT, "web"));
  const browser = await launch();
  try {
    await browser.page.send("Emulation.setDeviceMetricsOverride", VIEWPORT);
    await browser.page.goto(server.url, 45000);
    // The shell is static; wait for the worker bootstrap so the version pill
    // and the offline indicator settle instead of reading "v—".
    await browser.page
      .waitFor("window.PatentLint && window.PatentLint.state().ready === true", {
        timeout: 45000,
        label: "PatentLint ready",
      })
      .catch((error) => console.warn("warning: " + error.message));
    await browser.page.evaluate("document.fonts && document.fonts.ready");
    await sleep(600);
    await browser.page.screenshot(OUT);
    const state = await browser.page
      .evaluate("({ ready: !!(window.PatentLint && window.PatentLint.state().ready), version: document.getElementById('version-label').textContent })")
      .catch(() => ({}));
    console.log(`wrote ${OUT} (${VIEWPORT.width}x${VIEWPORT.height} @${VIEWPORT.deviceScaleFactor}x) ${JSON.stringify(state)}`);
  } finally {
    await browser.close();
    await server.close();
  }
}

main().catch((error) => {
  console.error(error);
  process.exit(1);
});
