// Optional ResizeObserver content-box measurements for Datastar signals.
import { attribute, getPath, mergePaths } from "../datastar.js";

const fields = new Map([["width", "number"], ["height", "number"], ["compact", "boolean"]]);
const pathSegment = /^[A-Za-z][A-Za-z0-9_-]*$/;
const reserved = new Set(["__proto__", "prototype", "constructor", "datastar"]);
const owners = new Map();
const elements = new WeakMap();

function validValue(type, value) {
  return type === "number" ? Number.isFinite(value) : typeof value === "boolean";
}

function pixels(mods, name, fallback) {
  if (!mods.has(name)) return fallback;
  const [raw, extra] = mods.get(name);
  if (extra !== undefined || !/^(0|[1-9][0-9]{0,5})$/.test(raw)) {
    throw new Error("dsx-resize requires one integer from 0 to 999999 for " + name);
  }
  return Number(raw);
}

function config(value, mods) {
  const bindings = [];
  const seen = new Set();
  for (const entry of value.split(";")) {
    const pair = entry.split("=").map((part) => part.trim());
    const [field, path] = pair;
    const type = fields.get(field);
    if (pair.length !== 2 || !type || seen.has(field) ||
        !path || path.length > 128 || !path.split(".").every((part) =>
          pathSegment.test(part) && !reserved.has(part))) {
      throw new Error("dsx-resize requires distinct width|height|compact=safeSignal bindings");
    }
    if (!validValue(type, getPath(path))) {
      throw new Error("dsx-resize requires a predeclared " + type + " signal: " + path);
    }
    const previous = owners.get(path);
    if (previous?.el.isConnected || bindings.some((binding) => binding.path === path)) {
      throw new Error("dsx-resize requires one owner per output signal: " + path);
    }
    // Core may initialize a morph replacement before cleaning up its disconnected predecessor.
    previous?.dispose();
    seen.add(field);
    bindings.push({ field, path, type });
  }

  for (const name of mods.keys()) {
    if (!seen.has("compact") || (name !== "enter" && name !== "exit")) {
      throw new Error("dsx-resize invalid modifier: " + name);
    }
  }
  const enter = pixels(mods, "enter", 320);
  const exit = pixels(mods, "exit", 360);
  if (enter >= exit) throw new Error("dsx-resize requires enter < exit");
  return { bindings, enter, exit };
}

attribute({
  name: "dsx-resize",
  requirement: { key: "denied", value: "must" },
  apply({ el, value, mods }) {
    if ([...el.attributes].filter(({ name }) => /^data-dsx-resize(?:__|$)/.test(name)).length !== 1) {
      throw new Error("dsx-resize requires one resize attribute per element");
    }
    // A morph can apply a new modifier spelling before cleaning up the old one.
    elements.get(el)?.();
    const { bindings, enter, exit } = config(value, mods);
    if (typeof window.ResizeObserver !== "function") return;

    let active = true;
    let frame = null;
    let pending;
    let compact;

    const publish = () => {
      frame = null;
      if (!active || !el.isConnected) return;
      const { width, height } = pending;
      if (compact === undefined || width <= enter) compact = width <= enter;
      else if (width >= exit) compact = false;

      const values = { width, height, compact };
      const changes = [];
      for (const { field, path, type } of bindings) {
        const current = getPath(path);
        if (validValue(type, current) && current !== values[field]) {
          changes.push([path, values[field]]);
        }
      }
      if (changes.length) mergePaths(changes);
    };

    const observer = new window.ResizeObserver((entries) => {
      if (!active || !el.isConnected) return;
      for (const { target, contentRect } of entries) {
        if (target !== el) continue;
        const { width, height } = contentRect;
        if (!Number.isFinite(width) || !Number.isFinite(height) || width < 0 || height < 0) continue;
        pending = { width: Math.round(width), height: Math.round(height) };
        // Leave native resize delivery before running effects that may lay out the page.
        if (frame === null) frame = window.requestAnimationFrame(publish);
      }
    });

    const dispose = () => {
      if (!active) return;
      active = false;
      observer.disconnect();
      if (frame !== null) window.cancelAnimationFrame(frame);
      for (const { path } of bindings) owners.delete(path);
      if (elements.get(el) === dispose) elements.delete(el);
    };

    try {
      observer.observe(el);
    } catch (error) {
      observer.disconnect();
      throw error;
    }
    const owner = { el, dispose };
    for (const { path } of bindings) owners.set(path, owner);
    elements.set(el, dispose);
    return dispose;
  },
});
