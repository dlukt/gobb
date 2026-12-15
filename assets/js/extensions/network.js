// Optional browser connectivity hint (Datastar Core 1.0.4).
import { attribute, getPath, mergePaths } from "../datastar.js";

const attributeName = "data-dsx-network";
const segment = /^[A-Za-z][A-Za-z0-9_-]*$/;
const reserved = new Set(["__proto__", "prototype", "constructor", "datastar"]);
let owner;

attribute({
  name: "dsx-network",
  apply({ el, rawKey, value }) {
    if (`data-${rawKey}` !== attributeName || !el.isConnected) return;
    if (owner) {
      if (owner.el !== el && owner.isCurrent()) return;
      // Core can apply a changed attribute before running its old cleanup.
      owner.dispose();
    }

    const path = value.trim();
    if (!path || path.length > 128 ||
        !path.split(".").every((part) => segment.test(part) && !reserved.has(part)) ||
        typeof getPath(path) !== "boolean" ||
        typeof window.navigator?.onLine !== "boolean") return;

    const isCurrent = () => el.isConnected && el.getAttribute(attributeName) === value;
    const binding = { el, isCurrent, dispose };

    function update() {
      if (owner !== binding || !isCurrent()) return;
      const online = window.navigator?.onLine;
      const current = getPath(path);
      if (typeof online === "boolean" && typeof current === "boolean" && current !== online) {
        mergePaths([[path, online]]);
      }
    }

    function dispose() {
      if (owner !== binding) return;
      owner = undefined;
      window.removeEventListener("online", update);
      window.removeEventListener("offline", update);
    }

    owner = binding;
    try {
      window.addEventListener("online", update);
      window.addEventListener("offline", update);
      update();
    } catch (error) {
      dispose();
      throw error;
    }
    return dispose;
  },
});
