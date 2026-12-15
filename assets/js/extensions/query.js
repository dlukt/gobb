// Optional Datastar extension: explicitly selected, client-only URL signals.
// Uses the public Datastar v1.0.4 exports; no bundler or global app controller.
import { attribute, effect, getPath, mergePaths } from "../datastar.js";

const segmentPattern = /^[a-zA-Z][a-zA-Z0-9_-]*$/;
const forbidden = new Set(["__proto__", "prototype", "constructor", "datastar"]);

function parseNames(value) {
  const names = value.split(",").map((name) => name.trim()).filter(Boolean);
  if (!names.length || new Set(names).size !== names.length) {
    throw new Error("dsx-query needs distinct signal names");
  }
  for (const name of names) {
    if (!name.split(".").every((part) => segmentPattern.test(part) && !forbidden.has(part))) {
      throw new Error("dsx-query accepts only safe signal paths");
    }
  }
  return names;
}

function readScalar(name) {
  const value = getPath(name);
  if (typeof value !== "string" && typeof value !== "boolean" &&
      !(typeof value === "number" && Number.isFinite(value))) {
    throw new Error("dsx-query requires a predeclared string, boolean or finite-number signal: " + name);
  }
  return value;
}

function decode(raw, fallback) {
  if (raw === null) return fallback;
  if (typeof fallback === "boolean") {
    return raw === "true" ? true : raw === "false" ? false : fallback;
  }
  if (typeof fallback === "number") {
    const parsed = raw.trim() === "" ? NaN : Number(raw);
    return Number.isFinite(parsed) ? parsed : fallback;
  }
  return raw;
}

attribute({
  name: "dsx-query",
  requirement: { key: "denied", value: "must" },
  apply({ value }) {
    const names = parseNames(value);
    const defaults = new Map(names.map((name) => [name, readScalar(name)]));
    let restoring = false;

    const restore = () => {
      restoring = true;
      try {
        const params = new URL(window.location.href).searchParams;
        mergePaths(names.map((name) => [name, decode(params.get(name), defaults.get(name))]));
      } finally {
        restoring = false;
      }
    };

    // Apply URL values before subscribing, so defaults cannot clobber the URL.
    restore();

    const dispose = effect(() => {
      // Read even during popstate to retain reactive subscriptions.
      const values = names.map((name) => [name, readScalar(name)]);
      if (restoring) return;

      const url = new URL(window.location.href);
      for (const [name, current] of values) {
        if (current === defaults.get(name)) {
          url.searchParams.delete(name);
        } else {
          url.searchParams.set(name, String(current));
        }
      }
      const next = url.pathname + url.search + url.hash;
      const previous = window.location.pathname + window.location.search + window.location.hash;
      if (next !== previous) window.history.replaceState(window.history.state, "", next);
    });

    window.addEventListener("popstate", restore);
    return () => {
      window.removeEventListener("popstate", restore);
      dispose();
    };
  },
});
