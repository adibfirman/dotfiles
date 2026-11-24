// Pure helpers that compare the imports of main.js with the modules that gpui-kit.d.ts declares.
import fs from "node:fs";
import path from "node:path";

const IMPORT_RE = /\bimport\s+([^;"']*?)\s*from\s*["']([^"']+)["']/gs;
const MODULE_LINE_RE = /^declare module "([^"]+)" \{/;
const EXPORT_DECL_RE =
  /^\s*export\s+(?:declare\s+)?(?:abstract\s+)?(?:async\s+)?(?:function|class|const|let|var|interface|type|enum|namespace)\s+([A-Za-z_$][\w$]*)/;
const EXPORT_LIST_RE = /^\s*export\s*\{([^}]*)\}/;
const REEXPORT_RE = /^\s*export\s*\*\s*from\s*["']([^"']+)["']/;

function cleanName(item) {
  const trimmed = item.trim().replace(/^type\s+/, "");
  return trimmed.split(/\s+as\s+/)[0].trim();
}

export function parseImports(jsText) {
  const result = [];
  for (const match of jsText.matchAll(IMPORT_RE)) {
    const clause = match[1].trim();
    const module = match[2];
    if (module.startsWith(".") || module.startsWith("/")) continue;
    const names = [];
    let defaultName = null;
    let namespace = false;
    const braces = clause.match(/\{([^}]*)\}/s);
    if (braces) {
      for (const item of braces[1].split(",")) {
        const name = cleanName(item);
        if (name) names.push(name);
      }
    }
    const rest = clause.replace(/\{[^}]*\}/s, "").trim();
    if (/\*\s*as\s+/.test(rest)) {
      namespace = true;
    } else {
      const def = rest.replace(/,\s*$/, "").trim();
      if (def) defaultName = def;
    }
    result.push({ module, names, defaultName, namespace });
  }
  return result;
}

export function parseDeclared(typingsText) {
  const map = new Map();
  let current = null;
  for (const line of typingsText.split("\n")) {
    const head = line.match(MODULE_LINE_RE);
    if (head) {
      current = { names: new Set(), hasDefault: false, reexports: [] };
      map.set(head[1], current);
      continue;
    }
    if (!current) continue;
    const decl = line.match(EXPORT_DECL_RE);
    if (decl) current.names.add(decl[1]);
    const list = line.match(EXPORT_LIST_RE);
    if (list) {
      for (const item of list[1].split(",")) {
        const parts = item.trim().split(/\s+as\s+/);
        const name = (parts[1] ?? parts[0]).trim();
        if (name) current.names.add(name);
      }
    }
    if (/^\s*export\s+default\b/.test(line)) current.hasDefault = true;
    const re = line.match(REEXPORT_RE);
    if (re) current.reexports.push(re[1]);
  }
  return map;
}

export function declaredNames(map, module, seen = new Set()) {
  const record = map.get(module);
  if (!record) return null;
  seen.add(module);
  const names = new Set(record.names);
  for (const other of record.reexports) {
    if (seen.has(other)) continue;
    const sub = declaredNames(map, other, seen);
    if (sub) for (const name of sub) names.add(name);
  }
  return names;
}

export function findMissing(importsList, declaredMap) {
  const problems = [];
  for (const imp of importsList) {
    const names = declaredNames(declaredMap, imp.module);
    if (!names) {
      problems.push({ module: imp.module, name: "(module not declared)" });
      continue;
    }
    for (const name of imp.names) {
      if (!names.has(name)) problems.push({ module: imp.module, name });
    }
    if (imp.defaultName && !declaredMap.get(imp.module).hasDefault) {
      problems.push({ module: imp.module, name: "default" });
    }
  }
  return problems;
}

export function formatMissing(list) {
  return list
    .map(
      ({ module, name }) =>
        `main.js imports "${name}" from "${module}", but gpui-kit.d.ts does not declare it there`,
    )
    .join("\n");
}

export function readInputs(dir) {
  const read = (file) => {
    const full = path.resolve(dir, file);
    if (!fs.existsSync(full)) throw new Error(`missing file: ${full}`);
    return fs.readFileSync(full, "utf8");
  };
  return { main: read("main.js"), typings: read("gpui-kit.d.ts") };
}
