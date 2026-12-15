// Optional, focus-scoped Datastar Core 1.0.4 keyboard expressions.
import { attribute, beginBatch, endBatch } from "../datastar.js";

const keys = new Map([
  ["escape", "Escape"],
  ["arrow-up", "ArrowUp"],
  ["arrow-down", "ArrowDown"],
  ["arrow-left", "ArrowLeft"],
  ["arrow-right", "ArrowRight"],
]);
const scope = "[data-dsx-shortcut-scope]";
const protectedTargets = [
  "[data-shortcuts-ignore]", "input", "textarea", "select", "button", "summary",
  "a[href]", "audio[controls]", "video[controls]", "dialog", "[popover]",
  ...[
    "alertdialog", "button", "checkbox", "combobox", "dialog", "grid", "link",
    "listbox", "menu", "menubar", "radio", "radiogroup", "scrollbar", "searchbox",
    "slider", "spinbutton", "switch", "tab", "tablist", "textbox", "toolbar", "tree", "treegrid",
  ].map((role) => `[role~="${role}"]`),
].join(",");

attribute({
  name: "dsx-shortcut",
  argNames: ["evt"],
  apply({ el, key, mods, rawKey, value, rx }) {
    const shift = key?.startsWith("shift-") ?? false;
    const expected = keys.get(shift ? key.slice("shift-".length) : key);
    if (!expected || (shift && expected === "Escape") || mods.size || !value.trim() ||
        el === document.body || el === document.documentElement) return;

    const name = `data-${rawKey}`;
    const onKeydown = (evt) => {
      if (evt.key !== expected || evt.shiftKey !== shift || evt.ctrlKey || evt.altKey || evt.metaKey ||
          evt.getModifierState("AltGraph") || evt.isComposing || evt.keyCode === 229 || evt.repeat ||
          evt.defaultPrevented || !evt.cancelable || el.getAttribute(name) !== value) return;

      // Require the keyboard event to originate at focus and honor the nearest
      // scope, even when that scope has no binding for this combination.
      const target = evt.composedPath()[0];
      if (!(target instanceof HTMLElement) || target !== document.activeElement ||
          target.getRootNode() !== document || target.closest(scope) !== el ||
          target.isContentEditable || target.closest(protectedTargets) ||
          document.designMode === "on" || document.fullscreenElement ||
          document.querySelector("dialog[open], :popover-open") ||
          document.getSelection()?.isCollapsed === false) return;

      // Like Core's event handler, expose evt and batch signal writes.
      // The expression owns cancellation, so a declined action preserves defaults.
      beginBatch();
      try {
        rx(evt);
      } finally {
        endBatch();
      }
    };
    el.addEventListener("keydown", onKeydown);
    return () => el.removeEventListener("keydown", onKeydown);
  },
});
