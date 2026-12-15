// Optional Datastar v1.0.4 extension for explicitly allowlisted UI signals.
// Never persist authentication, personal data or server-authoritative state.
import { attribute, effect, getPath, mergePaths } from "../datastar.js";

const namespacePattern = /^[A-Za-z][A-Za-z0-9_-]{0,63}$/;
const segmentPattern = /^[A-Za-z][A-Za-z0-9_-]*$/;
const forbidden = new Set(["__proto__", "prototype", "constructor", "datastar"]);
const maxSignals = 16;
const maxValueLength = 16 * 1024;
// Preserve original declared defaults across morph/re-attachment in this
// document; otherwise an already-restored signal could become its own
// "default" and silently erase the corresponding storage key.
const initialDefaults = new Map();

function parseConfig(raw) {
  const parts = raw.split(":").map((part) => part.trim());
  if (parts.length !== 3 || !["local", "session"].includes(parts[0]) ||
      !namespacePattern.test(parts[1])) {
    throw new Error("dsx-persist expects local|session:namespace:signal[,signal]");
  }
  const names = parts[2].split(",").map((name) => name.trim());
  if (!names.length || names.length > maxSignals ||
      names.some((name) => !name || name.length > 128) ||
      new Set(names).size !== names.length) {
    throw new Error("dsx-persist requires 1–16 unique signal paths");
  }
  for (const name of names) {
    if (!name.split(".").every((part) =>
      segmentPattern.test(part) && !forbidden.has(part))) {
      throw new Error("dsx-persist accepts only safe signal paths");
    }
  }
  return { kind: parts[0], namespace: parts[1], names };
}

function isScalar(value) {
  return typeof value === "string" || typeof value === "boolean" ||
    (typeof value === "number" && Number.isFinite(value));
}

function readScalar(name) {
  const value = getPath(name);
  if (!isScalar(value)) {
    throw new Error("dsx-persist requires a predeclared scalar signal: " + name);
  }
  return value;
}

function restoredValue(raw, fallback) {
  if (raw === null || raw.length > maxValueLength) return fallback;
  try {
    const value = JSON.parse(raw);
    if (typeof value === typeof fallback &&
        (typeof value !== "number" || Number.isFinite(value))) {
      return value;
    }
  } catch {
    // Discard malformed storage and retain the SSR/Datastar default.
  }
  return fallback;
}

attribute({
  name: "dsx-persist",
  requirement: { key: "denied", value: "must" },
  apply({ value }) {
    const { kind, namespace, names } = parseConfig(value);
    const defaults = new Map(names.map((name) => {
      const current = readScalar(name);
      const id = `${kind}:${namespace}:${name}`;
      if (!initialDefaults.has(id)) initialDefaults.set(id, current);
      return [name, initialDefaults.get(id)];
    }));
    // Storage access can fail in private/locked-down contexts. Keep the
    // application reactive even when browser persistence is unavailable.
    let storage;
    try {
      storage = kind === "local" ? window.localStorage : window.sessionStorage;
    } catch {
      return;
    }

    const keyFor = (name) => `dsx:persist:v1:${namespace}:${name}`;
    const restored = [];
    for (const name of names) {
      const initial = defaults.get(name);
      try {
        const loaded = restoredValue(storage.getItem(keyFor(name)), initial);
        if (loaded !== initial) restored.push([name, loaded]);
      } catch {
        // Storage disabled: do not replace the user's current UI state.
      }
    }
    // Hydrate before creating the reactive writer, never overwrite a stored
    // value with defaults during plugin initialization.
    if (restored.length) mergePaths(restored);

    const stop = effect(() => {
      for (const name of names) {
        const current = getPath(name);
        // Signal types can change during application interaction. Never
        // persist unsupported values or disrupt Datastar's effect runner.
        if (!isScalar(current) || typeof current !== typeof defaults.get(name)) {
          continue;
        }
        const key = keyFor(name);
        try {
          if (current === defaults.get(name)) {
            storage.removeItem(key);
          } else {
            const encoded = JSON.stringify(current);
            if (encoded.length <= maxValueLength &&
                storage.getItem(key) !== encoded) {
              storage.setItem(key, encoded);
            }
          }
        } catch {
          // QuotaExceededError, SecurityError, or disabled storage must not
          // interrupt Datastar's reactive application.
        }
      }
    });
    // Datastar calls the returned cleanup on DOM morph/removal.
    return stop;
  },
});
