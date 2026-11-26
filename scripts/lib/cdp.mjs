/* Minimal Chrome DevTools Protocol client for the reproducible browser
   evidence scripts. No npm dependencies: Node 22 ships fetch and WebSocket. */
import { spawn } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const CHROME = process.env.CHROME_BIN || "/usr/bin/google-chrome";

export class CDP {
  constructor(url) {
    this.url = url;
    this.next = 1;
    this.pending = new Map();
    this.listeners = new Set();
  }

  open() {
    return new Promise((resolve, reject) => {
      this.ws = new WebSocket(this.url);
      this.ws.addEventListener("open", () => resolve());
      this.ws.addEventListener("error", (event) => reject(new Error("CDP socket: " + (event.message || "error"))));
      this.ws.addEventListener("message", (event) => {
        const msg = JSON.parse(event.data);
        if (msg.id && this.pending.has(msg.id)) {
          const { resolve, reject } = this.pending.get(msg.id);
          this.pending.delete(msg.id);
          if (msg.error) reject(new Error(msg.error.message + " (" + msg.error.code + ")"));
          else resolve(msg.result);
          return;
        }
        if (msg.method) for (const listener of this.listeners) listener(msg);
      });
    });
  }

  send(method, params = {}, sessionId) {
    const id = this.next++;
    const payload = { id, method, params };
    if (sessionId) payload.sessionId = sessionId;
    return new Promise((resolve, reject) => {
      this.pending.set(id, { resolve, reject });
      this.ws.send(JSON.stringify(payload));
      setTimeout(() => {
        if (this.pending.has(id)) {
          this.pending.delete(id);
          reject(new Error("CDP timeout: " + method));
        }
      }, 120000);
    });
  }

  on(listener) {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  close() {
    try { this.ws.close(); } catch { /* already closed */ }
  }
}

export async function launch(options = {}) {
  const profile = mkdtempSync(join(tmpdir(), "pl-chrome-"));
  const args = [
    "--headless=new",
    "--remote-debugging-port=0",
    "--user-data-dir=" + profile,
    "--no-first-run",
    "--no-default-browser-check",
    "--disable-gpu",
    "--hide-scrollbars",
    "--disable-background-networking",
    "--disable-component-update",
    "--disable-features=Translate,MediaRouter",
    "--enable-precise-memory-info",
    "about:blank",
  ];
  const proc = spawn(CHROME, args, { stdio: ["ignore", "pipe", "pipe"] });
  const wsUrl = await new Promise((resolve, reject) => {
    let buf = "";
    let stderr = "";
    const timer = setTimeout(() => reject(new Error("Chrome did not start: " + stderr.slice(-800))), 30000);
    proc.stdout.on("data", (d) => { buf += d; });
    proc.stderr.on("data", (d) => {
      stderr += d;
      const match = (buf + stderr).match(/DevTools listening on (ws:\/\/\S+)/);
      if (match) { clearTimeout(timer); resolve(match[1]); }
    });
    proc.on("exit", (code) => { clearTimeout(timer); reject(new Error("Chrome exited " + code + ": " + stderr.slice(-800))); });
  });
  const cdp = new CDP(wsUrl);
  await cdp.open();
  const { targetId } = await cdp.send("Target.createTarget", { url: "about:blank" });
  const { sessionId } = await cdp.send("Target.attachToTarget", { targetId, flatten: true });
  const page = new Page(cdp, sessionId);
  await page.init();
  return {
    cdp, page, targetId, pid: proc.pid,
    async newPage(url = "about:blank", initScript) {
      const { targetId: id } = await cdp.send("Target.createTarget", { url: "about:blank" });
      const { sessionId: sid } = await cdp.send("Target.attachToTarget", { targetId: id, flatten: true });
      const next = new Page(cdp, sid);
      await next.init();
      if (initScript) await next.send("Page.addScriptToEvaluateOnNewDocument", { source: initScript });
      if (url && url !== "about:blank") await next.goto(url);
      return next;
    },
    async close() {
      try { await cdp.send("Browser.close"); } catch { /* ignore */ }
      cdp.close();
      proc.kill("SIGKILL");
      try { rmSync(profile, { recursive: true, force: true }); } catch { /* ignore */ }
    },
  };
}

export class Page {
  constructor(cdp, sessionId) {
    this.cdp = cdp;
    this.sessionId = sessionId;
    this.events = [];
    this.requests = [];
    this.consoleErrors = [];
    cdp.on((msg) => {
      if (msg.sessionId !== this.sessionId) return;
      if (msg.method === "Network.requestWillBeSent") this.requests.push({ id: msg.params.requestId, url: msg.params.request.url, method: msg.params.request.method, type: msg.params.type, at: Date.now() });
      if (msg.method === "Runtime.exceptionThrown") {
        const details = msg.params.exceptionDetails;
        this.consoleErrors.push((details.exception && details.exception.description) || details.text);
      }
      if (msg.method === "Log.entryAdded" && msg.params.entry.level === "error") {
        this.consoleErrors.push(msg.params.entry.text);
      }
      if (msg.method === "Network.loadingFinished") {
        const entry = this.requests.find((r) => r.id === msg.params.requestId);
        if (entry) entry.encodedBytes = msg.params.encodedDataLength;
      }
      this.events.push(msg);
    });
  }

  async init() {
    await this.send("Page.enable");
    await this.send("Runtime.enable");
    await this.send("Network.enable");
    await this.send("Log.enable");
  }

  send(method, params) { return this.cdp.send(method, params, this.sessionId); }

  async goto(url, timeout = 30000) {
    const loaded = this.waitEvent("Page.loadEventFired", timeout);
    await this.send("Page.navigate", { url });
    await loaded;
  }

  async reload(timeout = 30000) {
    const loaded = this.waitEvent("Page.loadEventFired", timeout);
    await this.send("Page.reload", { ignoreCache: false });
    await loaded;
  }

  waitEvent(method, timeout = 30000) {
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => { off(); reject(new Error("timeout waiting for " + method)); }, timeout);
      const off = this.cdp.on((msg) => {
        if (msg.sessionId === this.sessionId && msg.method === method) {
          clearTimeout(timer);
          off();
          resolve(msg.params);
        }
      });
    });
  }

  async evaluate(expression, { awaitPromise = true, byValue = true } = {}) {
    const result = await this.send("Runtime.evaluate", {
      expression,
      awaitPromise,
      returnByValue: byValue,
      userGesture: true,
    });
    if (result.exceptionDetails) {
      const detail = result.exceptionDetails.exception && result.exceptionDetails.exception.description;
      throw new Error("page exception: " + (detail || result.exceptionDetails.text));
    }
    return result.result.value;
  }

  async waitFor(expression, { timeout = 30000, interval = 100, label = expression } = {}) {
    const deadline = Date.now() + timeout;
    let lastError = null;
    while (Date.now() < deadline) {
      try {
        if (await this.evaluate(expression)) return true;
      } catch (error) {
        lastError = error;
      }
      await sleep(interval);
    }
    throw new Error("timeout waiting for " + label + (lastError ? " (" + lastError.message + ")" : ""));
  }

  async setFileInput(selector, path) {
    const { root } = await this.send("DOM.getDocument", { depth: -1 });
    const { nodeId } = await this.send("DOM.querySelector", { nodeId: root.nodeId, selector });
    if (!nodeId) throw new Error("no file input matches " + selector);
    await this.send("DOM.setFileInputFiles", { files: [path], nodeId });
  }

  async setOffline(offline) {
    await this.send("Network.emulateNetworkConditions", {
      offline,
      latency: 0,
      downloadThroughput: -1,
      uploadThroughput: -1,
    });
  }

  async setCPUThrottle(rate) {
    await this.send("Emulation.setCPUThrottlingRate", { rate });
  }

  async setMobile(width = 412, height = 915, dpr = 2.625) {
    await this.send("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: dpr, mobile: true });
  }

  async screenshot(path) {
    const { data } = await this.send("Page.captureScreenshot", { format: "png", captureBeyondViewport: false });
    const { writeFileSync } = await import("node:fs");
    writeFileSync(path, Buffer.from(data, "base64"));
  }

  networkDuring(startIndex) {
    return this.requests.slice(startIndex);
  }
}

export const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
