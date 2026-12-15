import { attribute } from "../datastar.js";

const attributeName = "data-dsx-clipboard";
const copying = "Copying...";
const failure = "Copy failed. Select the text and copy it manually.";
const sourceSelector = 'textarea[readonly], input[type="text"][readonly], input[type="url"][readonly]';

attribute({
  name: "dsx-clipboard",
  requirement: { key: "denied", value: "must" },
  apply({ el, value, mods }) {
    if (!(el instanceof HTMLButtonElement)) return;
    el.hidden = true;
    const ids = /^\s*([\w-]+)\s*->\s*([\w-]+)\s*$/.exec(value);
    if (!el.isConnected || el.type !== "button" || mods.size || !ids || ids[1] === ids[2]) return;

    const [, sourceID, statusID] = ids;
    const root = el.getRootNode();
    const getSource = () => {
      const source = root.getElementById(sourceID);
      if (source?.matches(sourceSelector) && !source.matches(":disabled")) return source;
    };
    const getStatus = () => {
      const status = root.getElementById(statusID);
      if (status instanceof HTMLElement && status.getAttribute("role") === "status" &&
          !status.contains(el) && !status.contains(getSource() ?? null)) return status;
    };
    if (!getSource() || !getStatus()) return;

    let active = true;
    let pending = null;
    const ownsButton = () => active && el.isConnected && el.getRootNode() === root &&
      el.getAttribute(attributeName) === value;
    const clearPending = () => {
      if (!pending) return;
      el.removeAttribute("aria-disabled");
      if (getStatus() === pending && pending.textContent === copying) pending.textContent = "";
      pending = null;
    };
    const onClick = async (event) => {
      if (!ownsButton() || el.type !== "button" || !event.isTrusted || event.defaultPrevented ||
          pending || el.getAttribute("aria-disabled") === "true") return;
      const source = getSource();
      const status = getStatus();
      if (!status) return;
      const text = source?.value;
      let message = failure;
      try {
        if (source && window.isSecureContext && navigator.userActivation?.isActive) {
          const clipboard = navigator.clipboard;
          if (typeof clipboard?.writeText === "function") {
            pending = status;
            el.setAttribute("aria-disabled", "true");
            status.textContent = copying;
            // Invoke the API in the trusted click, before yielding to the browser.
            await clipboard.writeText(text);
            message = "Copied.";
          }
        }
      } catch {
        // Browser policy, permissions or focus can reject the write.
      }
      if (!ownsButton()) return;
      if (getStatus() === status && getSource() === source && source?.value === text) {
        status.textContent = message;
      }
      clearPending();
    };

    // An in-place SSR morph can restore hidden or remove pending feedback
    // attributes without changing the opt-in attribute or the button node.
    const syncButton = () => {
      if (!ownsButton()) return;
      const hidden = el.type !== "button";
      if (el.hidden !== hidden) el.hidden = hidden;
      if (pending && el.getAttribute("aria-disabled") !== "true") {
        el.setAttribute("aria-disabled", "true");
      }
    };
    const observer = new MutationObserver(syncButton);
    observer.observe(el, { attributes: true, attributeFilter: ["hidden", "type", "aria-disabled"] });
    el.addEventListener("click", onClick);
    syncButton();
    return () => {
      active = false;
      observer.disconnect();
      el.removeEventListener("click", onClick);
      clearPending();
      el.hidden = true;
    };
  },
});
