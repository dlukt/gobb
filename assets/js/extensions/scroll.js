// Optional vertical scroll state for downstream applications (Datastar Core 1.0.4).
// Each opt-in owner selects its source and predeclared output signals.
import { attribute, getPath, mergePaths } from "../datastar.js";

const fields = new Map([
  ["y", "number"], ["max", "number"], ["direction", "string"], ["past", "boolean"],
]);
const reserved = new Set(["__proto__", "prototype", "constructor", "datastar"]);
const segmentPattern = /^[A-Za-z][A-Za-z0-9_-]*$/;
const owners = new Set();
const elements = new WeakMap();
const overlaps = (a, b) => a === b || a.startsWith(b + ".") || b.startsWith(a + ".");

function pixels(mods, name, fallback, minimum, maximum) {
  const tags = mods.get(name);
  if (!tags) return fallback;
  const values = [...tags];
  if (values.length !== 1 || !/^(0|[1-9][0-9]*)$/.test(values[0])) {
    throw new Error("dsx-scroll requires one integer pixel value for " + name);
  }
  const number = Number(values[0]);
  if (number < minimum || number > maximum) {
    throw new Error("dsx-scroll " + name + " is out of range");
  }
  return number;
}

function config(value, mods) {
  for (const [name, tags] of mods) {
    if (!["window", "enter", "exit", "distance"].includes(name) ||
        (name === "window" && tags.size)) {
      throw new Error("dsx-scroll unknown/invalid modifier: " + name);
    }
  }
  const enter = pixels(mods, "enter", 96, 1, 1000000);
  const exit = pixels(mods, "exit", 64, 0, 1000000);
  const distance = pixels(mods, "distance", 8, 1, 1000);
  if (exit >= enter) throw new Error("dsx-scroll requires exit < enter");

  const bindings = [];
  const seen = new Set();
  for (const entry of value.split(";")) {
    const pair = entry.split("=").map((part) => part.trim());
    const [field, path] = pair;
    if (pair.length !== 2 || !fields.has(field) || seen.has(field) ||
        !path || path.length > 128 || !path.split(".").every((part) =>
          segmentPattern.test(part) && !reserved.has(part))) {
      throw new Error("dsx-scroll requires distinct y|max|direction|past=safeSignal bindings");
    }
    const initial = getPath(path);
    if (typeof initial !== fields.get(field) ||
        (fields.get(field) === "number" && !Number.isFinite(initial)) ||
        (field === "direction" && !["idle", "up", "down"].includes(initial))) {
      throw new Error("dsx-scroll requires a predeclared " + fields.get(field) + " signal: " + path);
    }
    if (bindings.some((binding) => overlaps(binding.path, path)) ||
        [...owners].some((owner) => owner.some((binding) => overlaps(binding.path, path)))) {
      throw new Error("dsx-scroll output signals must have one owner and non-overlapping paths");
    }
    seen.add(field);
    bindings.push({ field, path, initial });
  }
  return { bindings, enter, exit, distance, windowSource: mods.has("window") };
}

attribute({
  name: "dsx-scroll",
  requirement: { key: "denied", value: "must" },
  apply({ el, value, mods }) {
    if ([...el.attributes].filter(({ name }) => /^data-dsx-scroll(?:__|$)/.test(name)).length !== 1) {
      throw new Error("dsx-scroll requires one scroll attribute per owner");
    }
    // Modifier changes replace the HTML attribute's name. Dispose the old
    // instance even if Core visits the new attribute before its old cleanup.
    elements.get(el)?.();
    const { bindings, enter, exit, distance, windowSource } = config(value, mods);
    const target = windowSource ? window : el;
    let active = true;
    let frame = null;
    let direction = "idle";
    let anchor = 0;
    let initialized = false;
    let past = bindings.find((binding) => binding.field === "past")?.initial ?? false;

    const measure = () => {
      const scroller = windowSource
        ? document.scrollingElement || document.documentElement : el;
      const max = Math.max(0, scroller.scrollHeight - scroller.clientHeight);
      const y = Math.min(max, Math.max(0, windowSource ? window.scrollY : el.scrollTop));
      return { y, max };
    };
    const sample = () => {
      if (!active || !el.isConnected) return;
      const { y, max } = measure();
      if (!initialized || y === 0) {
        direction = "idle";
        anchor = y;
        initialized = true;
      } else if (direction === "down") {
        if (y > anchor) anchor = y;
        else if (anchor - y >= distance) { direction = "up"; anchor = y; }
      } else if (direction === "up") {
        if (y < anchor) anchor = y;
        else if (y - anchor >= distance) { direction = "down"; anchor = y; }
      } else if (y - anchor >= distance) {
        direction = "down";
        anchor = y;
      } else if (anchor - y >= distance) {
        direction = "up";
        anchor = y;
      }
      if (y >= enter) past = true;
      else if (y <= exit) past = false;
      const snapshot = { y, max, direction, past };
      const changes = bindings.filter(({ field, path }) => getPath(path) !== snapshot[field])
        .map(({ field, path }) => [path, snapshot[field]]);
      if (changes.length) mergePaths(changes);
    };
    const schedule = () => {
      if (!active || frame !== null) return;
      frame = window.requestAnimationFrame(() => {
        frame = null;
        sample();
      });
    };
    const onScroll = (event) => {
      // Nested container events must never be interpreted as this source.
      if (windowSource) {
        if (event.target !== document && event.target !== window) return;
      } else if (event.target !== el) return;
      schedule();
    };
    let resize;
    const dispose = () => {
      if (!active) return;
      active = false;
      target.removeEventListener("scroll", onScroll);
      window.removeEventListener("resize", schedule);
      el.removeEventListener("dsx-scroll-refresh", schedule);
      resize?.disconnect();
      if (frame !== null) window.cancelAnimationFrame(frame);
      frame = null;
      owners.delete(bindings);
      if (elements.get(el) === dispose) elements.delete(el);
    };
    owners.add(bindings);
    elements.set(el, dispose);
    try {
      target.addEventListener("scroll", onScroll, { passive: true });
      window.addEventListener("resize", schedule, { passive: true });
      // Applications can resample after content-only changes, without fake
      // scrolling or coupling this module to their rendering/transport layer.
      el.addEventListener("dsx-scroll-refresh", schedule);
      if (!windowSource && typeof ResizeObserver === "function") {
        resize = new ResizeObserver(schedule);
        resize.observe(el);
      }
      // Subscribe before sampling restored native positions. Initialization
      // is synchronous, with no direction invented from the SSR default.
      sample();
    } catch (error) {
      dispose();
      throw error;
    }
    // Pending/stale frames are canceled and also protected by `active`.
    // Keep the last snapshot on removal; cleanup does not own application UI.
    return dispose;
  },
});
