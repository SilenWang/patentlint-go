/* ReportData difference attribution, shared by the browser dual-run view and
   the Node acceptance test.

   This is the JavaScript twin of internal/reportdiff: same path vocabulary
   (`checks[3].status`, `rubric.**`), same kinds, same rule that only a
   whitelist entry with a signature absorbs a difference. Keeping the two in
   step is what makes a difference seen in the tab pasteable into an issue.

   It parses with a small JSON reader instead of JSON.parse so number
   *spellings* stay comparable: 1e16 and 1e+16 decode to the same float, and a
   pydantic-version regression that changes only the spelling must not hide
   behind float equality. */

export const KIND = Object.freeze({
  CHANGED: "changed",
  ADDED: "added",
  REMOVED: "removed",
});

const NUMBER = Symbol("json-number");

/** Parse JSON text, keeping object key order and number spellings. */
export function parse(text) {
  let i = 0;
  const fail = (msg) => {
    throw new SyntaxError(`${msg} at ${i}`);
  };
  const ws = () => {
    while (i < text.length) {
      const c = text[i];
      if (c === " " || c === "\t" || c === "\n" || c === "\r") i++;
      else break;
    }
  };
  const readString = () => {
    const start = i;
    i++; // opening quote
    while (i < text.length) {
      const c = text[i];
      if (c === "\\") {
        i += 2;
        continue;
      }
      i++;
      if (c === '"') break;
    }
    if (text[i - 1] !== '"') fail("unterminated string");
    return JSON.parse(text.slice(start, i));
  };
  const readValue = () => {
    ws();
    const c = text[i];
    if (c === "{") {
      i++;
      const map = new Map();
      ws();
      if (text[i] === "}") {
        i++;
        return { map };
      }
      for (;;) {
        ws();
        if (text[i] !== '"') fail("expected object key");
        const key = readString();
        ws();
        if (text[i] !== ":") fail("expected ':'");
        i++;
        map.set(key, readValue());
        ws();
        if (text[i] === ",") {
          i++;
          continue;
        }
        if (text[i] === "}") {
          i++;
          return { map };
        }
        fail("expected ',' or '}'");
      }
    }
    if (c === "[") {
      i++;
      const arr = [];
      ws();
      if (text[i] === "]") {
        i++;
        return { arr };
      }
      for (;;) {
        arr.push(readValue());
        ws();
        if (text[i] === ",") {
          i++;
          continue;
        }
        if (text[i] === "]") {
          i++;
          return { arr };
        }
        fail("expected ',' or ']'");
      }
    }
    if (c === '"') return { str: readString() };
    if (text.startsWith("true", i)) {
      i += 4;
      return { bool: true };
    }
    if (text.startsWith("false", i)) {
      i += 5;
      return { bool: false };
    }
    if (text.startsWith("null", i)) {
      i += 4;
      return { null: true };
    }
    const m = /^-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?/.exec(text.slice(i));
    if (m) {
      i += m[0].length;
      return { [NUMBER]: m[0] };
    }
    fail("unexpected token");
  };
  const value = readValue();
  ws();
  if (i !== text.length) fail("trailing data");
  return value;
}

const isObject = (v) => v && typeof v === "object" && v.map instanceof Map;
const isArray = (v) => v && typeof v === "object" && Array.isArray(v.arr);
const isNumber = (v) => v && v[NUMBER] !== undefined;
const isScalar = (v) => !isObject(v) && !isArray(v);

function scalarText(v) {
  if (isNumber(v)) return v[NUMBER];
  if (v.null) return "null";
  if (v.bool !== undefined) return String(v.bool);
  return String(v.str);
}

function scalarEqual(a, b) {
  if (a[NUMBER] !== undefined && b[NUMBER] !== undefined) return a[NUMBER] === b[NUMBER];
  if (a.null && b.null) return true;
  if (a.bool !== undefined && b.bool !== undefined) return a.bool === b.bool;
  if (a.str !== undefined && b.str !== undefined) return a.str === b.str;
  return false;
}

function scalarJSON(v) {
  if (v[NUMBER] !== undefined) return Number(v[NUMBER]);
  if (v.null) return null;
  if (v.bool !== undefined) return v.bool;
  return v.str;
}

const joinPath = (path, key) => (path === "" ? key : `${path}.${key}`);
const rootPath = (path) => (path === "" ? "$" : path);

export function walk(path, left, right, out) {
  if (isObject(left) || isObject(right)) {
    if (!isObject(left) || !isObject(right)) {
      out.push({ path: rootPath(path), kind: KIND.CHANGED, left: dump(left), right: dump(right) });
      return;
    }
    const keys = [];
    for (const key of left.map.keys()) keys.push(key);
    for (const key of right.map.keys()) if (!left.map.has(key)) keys.push(key);
    keys.sort();
    for (const key of keys) {
      const child = joinPath(path, key);
      const hasL = left.map.has(key);
      const hasR = right.map.has(key);
      if (hasL && hasR) walk(child, left.map.get(key), right.map.get(key), out);
      else if (hasL) out.push({ path: child, kind: KIND.REMOVED, left: dump(left.map.get(key)) });
      else out.push({ path: child, kind: KIND.ADDED, right: dump(right.map.get(key)) });
    }
    return;
  }
  if (isArray(left) || isArray(right)) {
    if (!isArray(left) || !isArray(right)) {
      out.push({ path: rootPath(path), kind: KIND.CHANGED, left: dump(left), right: dump(right) });
      return;
    }
    const n = Math.max(left.arr.length, right.arr.length);
    for (let idx = 0; idx < n; idx++) {
      const child = `${path}[${idx}]`;
      if (idx < left.arr.length && idx < right.arr.length) walk(child, left.arr[idx], right.arr[idx], out);
      else if (idx < left.arr.length) out.push({ path: child, kind: KIND.REMOVED, left: dump(left.arr[idx]) });
      else out.push({ path: child, kind: KIND.ADDED, right: dump(right.arr[idx]) });
    }
    return;
  }
  if (!scalarEqual(left, right)) {
    const diff = { path: rootPath(path), kind: KIND.CHANGED, left: scalarJSON(left), right: scalarJSON(right) };
    // Keep the source spelling for numbers: `20.0` vs `20` is a real
    // difference for a pydantic-version regression, but JSON.stringify would
    // render both as `20` and the UI would look self-contradictory.
    if (isNumber(left) || isNumber(right)) {
      diff.left_text = scalarText(left);
      diff.right_text = scalarText(right);
    }
    out.push(diff);
  }
}

function dump(v) {
  if (isObject(v)) {
    const o = {};
    for (const [k, val] of v.map) o[k] = dump(val);
    return o;
  }
  if (isArray(v)) return v.arr.map(dump);
  return scalarJSON(v);
}

/* Path matching mirrors internal/reportdiff.matchPath. */
export function splitPath(p) {
  const out = [];
  let cur = "";
  for (let i = 0; i < p.length; i++) {
    const c = p[i];
    if (c === ".") {
      if (cur) out.push(cur);
      cur = "";
    } else if (c === "[") {
      if (cur) {
        out.push(cur);
        cur = "";
      }
      let j = i;
      while (j < p.length && p[j] !== "]") j++;
      if (j < p.length) {
        out.push(p.slice(i, j + 1));
        i = j;
      }
    } else {
      cur += c;
    }
  }
  if (cur) out.push(cur);
  return out;
}

const isIndexSegment = (s) => s.length >= 3 && s[0] === "[" && s[s.length - 1] === "]";

export function matchPath(pattern, path) {
  if (!pattern) return false;
  if (pattern === path) return true;
  if (pattern.endsWith(".**")) {
    const ps = splitPath(pattern.slice(0, -3));
    const ts = splitPath(path);
    if (ps.length > ts.length) return false;
    return ps.every((seg, i) => seg === "*" || seg === "[*]" || seg === ts[i]);
  }
  const ps = splitPath(pattern);
  const ts = splitPath(path);
  if (ps.length !== ts.length) return false;
  return ps.every((seg, i) => {
    if (seg === "*") return !isIndexSegment(ts[i]);
    if (seg === "[*]") return isIndexSegment(ts[i]);
    return seg === ts[i];
  });
}

export function matchWhitelist(whitelist, difference) {
  for (const entry of whitelist || []) {
    if (!entry || !entry.signed_off_by || !entry.signed_off_by.trim()) continue;
    if (entry.kind && entry.kind !== "any" && entry.kind !== difference.kind) continue;
    if (matchPath(entry.path, difference.path)) return entry;
  }
  return null;
}

/**
 * Compare two ReportData JSON texts.
 *
 * @param {string} leftText  Go/WASM report (normalized JSON + newline)
 * @param {string} rightText Python report (Pyodide/oracle, normalized JSON)
 * @param {Array} whitelist  signed-off entries
 * @param {{leftSha256?: string, rightSha256?: string}} [hashes]
 */
export function compare(leftText, rightText, whitelist = [], hashes = {}) {
  const differences = [];
  walk("", parse(leftText), parse(rightText), differences);
  const result = {
    identical: leftText === rightText,
    left_sha256: hashes.leftSha256 || "",
    right_sha256: hashes.rightSha256 || "",
    differences,
    whitelisted: [],
    unclassified: [],
  };
  if (!result.identical && differences.length === 0) {
    differences.push({ path: "$", kind: KIND.CHANGED, left: leftText, right: rightText });
  }
  differences.sort((a, b) => (a.path < b.path ? -1 : a.path > b.path ? 1 : 0));
  for (const d of differences) {
    if (matchWhitelist(whitelist, d)) result.whitelisted.push(d);
    else result.unclassified.push(d);
  }
  return result;
}

/**
 * Hex SHA-256, using WebCrypto or Node's crypto.
 *
 * Accepts bytes or a string. Strings are UTF-8 encoded first because
 * `crypto.subtle.digest` rejects a string outright in the browser
 * (`The provided value is not of type '(ArrayBuffer or ArrayBufferView)'`).
 * Node already hashed a string as UTF-8 via `Buffer.from`, so this keeps both
 * runtimes on the same bytes.
 */
export async function sha256Hex(input) {
  const bytes = typeof input === "string" ? new TextEncoder().encode(input) : input;
  const nodeCrypto = globalThis.process && globalThis.process.versions && globalThis.process.versions.node
    ? await import("node:crypto")
    : null;
  if (nodeCrypto) {
    return nodeCrypto.createHash("sha256").update(Buffer.from(bytes)).digest("hex");
  }
  const digest = await globalThis.crypto.subtle.digest("SHA-256", bytes);
  return Array.from(new Uint8Array(digest), (b) => b.toString(16).padStart(2, "0")).join("");
}
