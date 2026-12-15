// Optional IntersectionObserver -> boolean Datastar signal bridge.
// Datastar Core already provides data-on-intersect for actions and requests;
// this extension only adds a reactive visibility state.
import { attribute, getPath, mergePaths } from "../datastar.js";

const segmentPattern = /^[A-Za-z][A-Za-z0-9_-]*$/;
const forbidden = new Set(["__proto__", "prototype", "constructor", "datastar"]);
const supportedMods = new Set(["once", "half", "full", "threshold", "margin"]);

function numberModifier(mods, name, maximum, integerOnly = false) {
  const tags = mods.get(name);
  if (!tags || tags.size !== 1) {
    throw new Error("dsx-intersect expects a single number for " + name);
  }
  const raw = [...tags][0];
  if (!/^(?:0|[1-9][0-9]*)(?:\.[0-9]+)?$/.test(raw) ||
      (integerOnly && raw.includes("."))) {
    throw new Error("dsx-intersect invalid " + name + " modifier");
  }
  const number = Number(raw);
  if (!Number.isFinite(number) || number < 0 || number > maximum) {
    throw new Error("dsx-intersect " + name + " is out of range");
  }
  return number;
}

function config(value, mods) {
  const path = value.trim();
  if (!path || path.length > 128 ||
      !path.split(".").every((part) => segmentPattern.test(part) && !forbidden.has(part))) {
    throw new Error("dsx-intersect requires a safe, predeclared boolean signal path");
  }
  if (typeof getPath(path) !== "boolean") {
    throw new Error("dsx-intersect signal must already be boolean: " + path);
  }

  for (const [name, tags] of mods) {
    if (!supportedMods.has(name)) throw new Error("dsx-intersect unknown modifier: " + name);
    if (name !== "threshold" && name !== "margin" && tags.size) {
      throw new Error("dsx-intersect modifier does not accept values: " + name);
    }
  }
  const chosen = ["half", "full", "threshold"].filter((name) => mods.has(name));
  if (chosen.length > 1) {
    throw new Error("dsx-intersect accepts only one threshold modifier");
  }
  const threshold = mods.has("full") ? 1
    : mods.has("half") ? 0.5
    : mods.has("threshold") ? numberModifier(mods, "threshold", 100) / 100
    : 0;
  // Numeric rootMargin uses pixels on all four sides; 200px prefetches
  // slightly before an element enters the viewport.
  const margin = mods.has("margin") ? numberModifier(mods, "margin", 2000, true) : 0;
  return { path, threshold, margin, once: mods.has("once") };
}

attribute({
  name: "dsx-intersect",
  requirement: { key: "denied", value: "must" },
  apply({ el, value, mods }) {
    const { path, threshold, margin, once } = config(value, mods);
    // The boolean value itself is the latch across morphs for __once.
    if (once && getPath(path)) return;
    // Keep the SSR default if IntersectionObserver is unavailable.
    if (typeof window.IntersectionObserver !== "function") return;

    let active = true;
    const observer = new window.IntersectionObserver((entries) => {
      if (!active) return;
      for (const entry of entries) {
        if (entry.target !== el) continue;
        const visible = entry.isIntersecting &&
          (threshold === 0 || entry.intersectionRatio >= threshold);
        if (once && !visible) continue;
        if (getPath(path) !== visible) mergePaths([[path, visible]]);
        if (once && visible) {
          active = false;
          observer.disconnect();
          break;
        }
      }
    }, {
      rootMargin: `${margin}px`,
      // Explicit 0 ensures exit notifications even for high thresholds.
      threshold: threshold === 0 ? 0 : [0, threshold],
    });

    try {
      observer.observe(el);
    } catch (error) {
      active = false;
      observer.disconnect();
      throw error;
    }

    return () => {
      active = false;
      observer.disconnect();
      // Live visibility signals cannot stay true after their owner is
      // removed. Once/latch signals intentionally retain their true value.
      if (!once && getPath(path) === true) mergePaths([[path, false]]);
    };
  },
});
