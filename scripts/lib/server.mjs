/* Static server for the evidence runs: same MIME types, gzip and cache policy
   the PWA expects from a real host, plus a byte ledger so the transfer-size
   gate measures what actually crossed the wire. */
import { createServer } from "node:http";
import { readFile, stat } from "node:fs/promises";
import { extname, join, normalize, resolve } from "node:path";
import { gzipSync } from "node:zlib";

const TYPES = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".webmanifest": "application/manifest+json",
  ".wasm": "application/wasm",
  ".png": "image/png",
  ".svg": "image/svg+xml",
};

const COMPRESSIBLE = new Set([".html", ".js", ".mjs", ".css", ".json", ".webmanifest", ".wasm", ".svg"]);
const NO_CACHE = new Set(["/sw.js", "/release.json", "/index.html", "/"]);

export async function startServer(root, port = 0) {
  const base = resolve(root);
  const gzipCache = new Map();
  const ledger = [];

  const server = createServer(async (req, res) => {
    try {
      const url = new URL(req.url, "http://localhost");
      let pathname = decodeURIComponent(url.pathname);
      if (pathname.endsWith("/")) pathname += "index.html";
      const file = normalize(join(base, pathname));
      if (!file.startsWith(base)) { res.writeHead(403).end(); return; }
      const info = await stat(file).catch(() => null);
      if (!info || !info.isFile()) {
        res.writeHead(404, { "content-type": "text/plain" }).end("not found");
        return;
      }

      const ext = extname(file);
      let body = await readFile(file);
      const headers = {
        "content-type": TYPES[ext] || "application/octet-stream",
        "service-worker-allowed": "/",
        "vary": "accept-encoding",
      };
      const gzip = (req.headers["accept-encoding"] || "").includes("gzip") && COMPRESSIBLE.has(ext) && body.length > 1024;
      if (gzip) {
        const key = `${file}:${info.mtimeMs}:${info.size}`;
        if (!gzipCache.has(key)) gzipCache.set(key, gzipSync(body, { level: 9 }));
        body = gzipCache.get(key);
        headers["content-encoding"] = "gzip";
      }
      if (NO_CACHE.has(pathname)) headers["cache-control"] = "no-cache";
      else if (pathname.startsWith("/dist/")) headers["cache-control"] = "public, max-age=31536000, immutable";
      headers["content-length"] = String(body.length);
      ledger.push({ path: pathname, bytes: body.length, at: Date.now() });
      res.writeHead(200, headers).end(body);
    } catch (error) {
      res.writeHead(500, { "content-type": "text/plain" }).end(String(error));
    }
  });

  await new Promise((done) => server.listen(port, "127.0.0.1", done));
  const address = server.address();
  return {
    url: `http://127.0.0.1:${address.port}`,
    ledger,
    reset: () => ledger.splice(0, ledger.length),
    close: () => new Promise((done) => server.close(done)),
  };
}
