// Optional media-query -> boolean Datastar signal bridge (Datastar Core 1.0.4).
// Explicit opt-in. No custom app controller, network requests or storage.
import { attribute, getPath, mergePaths } from "../datastar.js";

const segmentPattern = /^[A-Za-z][A-Za-z0-9_-]*$/;
const forbidden = new Set(["__proto__", "prototype", "constructor", "datastar"]);
const maxQueries = 16;
const maxPathLength = 128;
const maxQueryLength = 512;

function parseBindings(value) {
  const entries = value.split(";").map((part) => part.trim());
  if (entries.length < 1 || entries.length > maxQueries ||
      entries.some((part) => !part)) {
    throw new Error("dsx-media requires 1–16 nonempty signal=query bindings");
  }

  const bindings = [];
  const paths = [];
  for (const entry of entries) {
    const split = entry.indexOf("=");
    const name = entry.slice(0, split).trim();
    const query = entry.slice(split + 1).trim();
    if (split <= 0 || !name || name.length > maxPathLength ||
        !query || query.length > maxQueryLength ||
        !name.split(".").every((part) =>
          segmentPattern.test(part) && !forbidden.has(part))) {
      throw new Error("dsx-media requires safe booleanSignal=CSS media query bindings");
    }
    // The Datastar paths are hierarchical, so an owner cannot write both
    // 'ui' and 'ui.compact'. Reject ambiguous overlapping paths.
    if (paths.some((other) => other === name ||
        other.startsWith(name + ".") || name.startsWith(other + "."))) {
      throw new Error("dsx-media signal paths must be distinct and non-overlapping");
    }
    if (typeof getPath(name) !== "boolean") {
      throw new Error("dsx-media requires a predeclared boolean signal: " + name);
    }
    paths.push(name);
    bindings.push([name, query]);
  }
  return bindings;
}

attribute({
  name: "dsx-media",
  requirement: { key: "denied", value: "must" },
  apply({ value }) {
    const bindings = parseBindings(value);
    // In browsers without matchMedia, leave SSR defaults unchanged.
    if (typeof window.matchMedia !== "function") return;

    const queries = bindings.map(([name, query]) => {
      const media = window.matchMedia(query);
      return { name, media };
    });
    let active = true;
    const registered = [];

    const update = (name, media) => {
      if (!active) return;
      const matches = media.matches;
      if (typeof matches === "boolean" && getPath(name) !== matches) {
        mergePaths([[name, matches]]);
      }
    };

    try {
      for (const { name, media } of queries) {
        const listener = () => update(name, media);
        if (typeof media.addEventListener === "function") {
          media.addEventListener("change", listener);
          registered.push(() => media.removeEventListener("change", listener));
        } else if (typeof media.addListener === "function") {
          // Legacy MediaQueryList API for older browser/WebView versions.
          media.addListener(listener);
          registered.push(() => media.removeListener(listener));
        } else {
          throw new Error("dsx-media requires MediaQueryList change listeners");
        }
      }
      // Subscribe first, then snapshot current match results. Multiple
      // initial signals merge in one Datastar batch.
      const initial = queries.map(({ name, media }) => [name, media.matches]);
      mergePaths(initial);
    } catch (error) {
      active = false;
      for (const remove of registered) remove();
      throw error;
    }

    return () => {
      active = false;
      for (const remove of registered) remove();
    };
  },
});
