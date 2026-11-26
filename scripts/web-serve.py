#!/usr/bin/env python
"""Serve the built PWA for local evidence runs.

Correct MIME types (WASM instantiation and the manifest both fail silently
otherwise) and cache headers that mirror a static host: immutable versioned
artifacts, always-revalidate for the worker and the release manifest.

    pixi run web:serve -- --port 4173
"""
from __future__ import annotations

import argparse
import functools
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

EXTRA_TYPES = {
    ".wasm": "application/wasm",
    ".webmanifest": "application/manifest+json",
    ".js": "text/javascript; charset=utf-8",
    ".json": "application/json; charset=utf-8",
    ".css": "text/css; charset=utf-8",
    ".svg": "image/svg+xml",
}

NO_CACHE = {"/sw.js", "/release.json", "/index.html", "/"}


class Handler(SimpleHTTPRequestHandler):
    extensions_map = {**SimpleHTTPRequestHandler.extensions_map, **EXTRA_TYPES}

    def end_headers(self) -> None:
        path = self.path.split("?", 1)[0]
        if path in NO_CACHE or path.startswith("/dist/"):
            self.send_header("Cache-Control", "no-cache" if path in NO_CACHE else "public, max-age=31536000, immutable")
        self.send_header("Service-Worker-Allowed", "/")
        super().end_headers()

    def log_message(self, fmt: str, *args) -> None:  # keep evidence logs one line per request
        super().log_message("%s " + fmt, self.address_string(), *args)


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--port", type=int, default=4173)
    parser.add_argument("--root", default="web")
    parser.add_argument("--host", default="127.0.0.1")
    args = parser.parse_args()
    root = Path(args.root).resolve()
    if not (root / "release.json").is_file():
        raise SystemExit(f"{root} has no release.json; run `pixi run web:build` first")
    handler = functools.partial(Handler, directory=str(root))
    server = ThreadingHTTPServer((args.host, args.port), handler)
    print(f"serving {root} at http://{args.host}:{args.port}/", flush=True)
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        server.server_close()


if __name__ == "__main__":
    main()
