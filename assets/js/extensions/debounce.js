// Optional trailing scalar state for arbitrary signal writers, not event debounce.
import { attribute, effect, getPath, mergePaths, root, startPeeking, stopPeeking } from "../datastar.js";

const bindings = new Set();
const elements = new WeakMap();
const segment = /^[A-Za-z_][A-Za-z0-9_-]*$/;
const reserved = new Set(["__proto__", "prototype", "constructor", "datastar"]);
const overlaps = (a, b) => a === b || a.startsWith(b + ".") || b.startsWith(a + ".");
const scalar = (value, type = typeof value) => typeof value === type &&
  (type === "string" || type === "boolean" || (type === "number" && Number.isFinite(value)));

function peek(path) {
  startPeeking();
  try { return getPath(path); }
  finally { stopPeeking(); }
}

function reaches(from, target) {
  const pending = [from];
  const seen = new Set();
  while (pending.length) {
    const path = pending.pop();
    if (overlaps(path, target)) return true;
    if (seen.has(path)) continue;
    seen.add(path);
    for (const binding of bindings) {
      if (overlaps(path, binding.source)) pending.push(binding.output);
    }
  }
  return false;
}

function config(value, mods) {
  let delay = 300;
  for (const [name, tags] of mods) {
    const values = [...tags];
    const match = values.length === 1 && /^(0|[1-9][0-9]*)ms$/.exec(values[0]);
    if (name !== "delay" || !match || Number(match[1]) > 60000) {
      throw new Error("dsx-debounce accepts only __delay.Nms (integer 0–60000)");
    }
    delay = Number(match[1]);
  }
  const pair = value.split("->").map((part) => part.trim());
  if (pair.length !== 2 || !pair.every((path) => path && path.length <= 128 &&
      path.split(".").every((part) => segment.test(part) && !reserved.has(part)))) {
    throw new Error("dsx-debounce requires one safe source.path -> output.path pair");
  }
  const [source, output] = pair;
  if (overlaps(source, output)) throw new Error("dsx-debounce requires distinct non-overlapping paths");
  const initial = peek(source);
  const type = typeof initial;
  if (!scalar(initial) || !scalar(peek(output), type)) {
    throw new Error("dsx-debounce requires predeclared same-type string, boolean or finite number signals");
  }
  if ([...bindings].some((binding) => overlaps(binding.output, output))) {
    throw new Error("dsx-debounce output must have one owner");
  }
  if (reaches(output, source)) throw new Error("dsx-debounce bindings must not form a cycle");
  return { source, output, type, delay };
}

attribute({
  name: "dsx-debounce",
  requirement: { key: "denied", value: "must" },
  apply({ el, value, mods }) {
    // Modifier changes rename the attribute. Release any previous instance
    // even when Core visits the replacement before its old cleanup.
    elements.get(el)?.();
    const attributes = [...el.attributes].filter(({ name }) => /^data-dsx-debounce(?:__|$)/.test(name));
    if (attributes.length !== 1) throw new Error("dsx-debounce requires one attribute per owner");
    const name = attributes[0].name;
    const raw = el.getAttribute(name);
    const binding = config(value, mods);
    const { source, output, type, delay } = binding;
    const parts = source.split(".");
    let active = true;
    let timer = null;
    let revision = 0;
    let publishing = false;
    let observed = false;
    let previous;
    let stop;
    const readSource = () => {
      let current = root;
      for (const part of parts) {
        // Core's `has` trap tracks key presence. Unlike reading a missing
        // property, this does not invent an empty-string signal. Presence
        // tracking keeps deletion/recreation observable in the pinned Core.
        if (current === null || typeof current !== "object" || !(part in current) ||
            !Object.prototype.hasOwnProperty.call(current, part)) return;
        current = current[part];
      }
      return current;
    };
    const cancel = () => {
      revision++;
      if (timer !== null) window.clearTimeout(timer);
      timer = null;
    };
    const dispose = () => {
      if (!active) return;
      active = false;
      cancel();
      stop?.();
      bindings.delete(binding);
      if (elements.get(el) === dispose) elements.delete(el);
    };
    bindings.add(binding);
    elements.set(el, dispose);
    try {
      stop = effect(() => {
        const next = readSource();
        // Ancestor key changes may rerun the effect without changing this
        // source. They must not postpone a pending value's quiet period.
        if (observed && Object.is(next, previous)) return;
        observed = true;
        previous = next;
        cancel();
        if (publishing || !active || !scalar(next, type) || peek(output) === next) return;
        const scheduled = revision;
        timer = window.setTimeout(() => {
          // Check identity before touching `timer`: an intentionally delivered
          // stale callback must not erase a newer pending timer's handle.
          if (!active || scheduled !== revision || !el.isConnected || el.getAttribute(name) !== raw) return;
          timer = null;
          if (peek(source) !== next || peek(output) === next) return;
          publishing = true;
          try { mergePaths([[output, next]]); }
          finally { publishing = false; }
        }, delay);
      });
    } catch (error) {
      dispose();
      throw error;
    }
    return dispose;
  },
});
