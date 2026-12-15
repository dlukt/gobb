// Optional, reusable GET-form enhancement for server-rendered Datastar views.
// Native GET forms remain the fallback. Datastar owns SSE parsing and DOM morphing.
import { actions, attribute } from "../datastar.js";

const signalName = /^[A-Za-z][A-Za-z0-9_]*$/;
const own = (object, key) => Object.prototype.hasOwnProperty.call(object, key);

function canonicalPath(value, form) {
  if (typeof value !== "string" || !value.startsWith("/") ||
      value.startsWith("//") || value.includes("\\") || value.includes("#")) {
    throw new Error("dsx-navigate expects a same-origin absolute path");
  }
  const url = new URL(value, window.location.origin);
  const action = new URL(form.action, window.location.href);
  if (url.origin !== window.location.origin || url.pathname !== action.pathname ||
      url.searchParams.has("datastar")) {
    throw new Error("dsx-navigate canonical URL is outside the form route");
  }
  return url.pathname + url.search;
}

function syncRouteTargets(path) {
  const url = new URL(path, window.location.origin);
  for (const el of document.querySelectorAll("[data-dsx-navigation-sync]")) {
    switch (el.getAttribute("data-dsx-navigation-sync")) {
      case "action":
        if (el instanceof HTMLFormElement) el.setAttribute("action", path);
        break;
      case "value":
        if (el instanceof HTMLInputElement) el.value = path;
        break;
      case "hide-without-query":
        if (el instanceof HTMLElement) el.hidden = url.search === "";
        break;
      case "clear-text":
        el.textContent = "";
        break;
    }
  }
  // A JS-rendering crawler should not see a canonical link for stale filters.
  const canonical = document.querySelector('link[rel="canonical"]');
  if (canonical) {
    // Respect the public BASE_URL (which may differ from the request host).
    const publicOrigin = new URL(canonical.href).origin;
    canonical.setAttribute("href", new URL(path, publicOrigin).href);
  }
}

attribute({
  name: "dsx-navigate",
  requirement: { key: "denied", value: "must" },
  apply({ el: form, value: canonicalSignal, error }) {
    if (!(form instanceof HTMLFormElement) || form.method.toUpperCase() !== "GET" ||
        !signalName.test(canonicalSignal) || canonicalSignal === "datastar") {
      throw new Error("dsx-navigate requires a GET form and a flat canonical signal name");
    }

    const status = form.querySelector("[data-dsx-navigation-status]");
    let active;
    let activeTask;
    let generation = 0;
    let attached = true;
    // Datastar applies SSE DOM patches before a request finishes. Keep this
    // state across cancellations; the next request inherits any dirty DOM.
    let uncommittedPatch = false;
    let nativeBypass = false;

    const onPopstate = () => {
      // A full document restores the URL, controls and server-rendered data
      // together. Never display DOM snapshots from a different filter.
      active?.abort();
      window.location.reload();
    };

    const onSubmit = (event) => {
      if (nativeBypass || event.defaultPrevented || !attached) return;
      // Named submitters and form overrides belong to the browser. The pinned
      // Datastar form action adds a temporary submit-preventing listener while
      // fetching. Wait for that listener's cleanup before resubmitting natively.
      const submitter = event.submitter;
      if (submitter && ["formaction", "formmethod", "formenctype", "formtarget", "formnovalidate", "name"]
        .some((name) => submitter.hasAttribute(name))) {
        if (!active) return;
        event.preventDefault();
        const previousTask = activeTask;
        active.abort();
        ++generation;
        active = undefined;
        void (async () => {
          await previousTask;
          if (!attached || !form.isConnected) return;
          nativeBypass = true;
          try {
            form.requestSubmit(submitter);
          } finally {
            nativeBypass = false;
          }
        })();
        return;
      }
      if (!form.checkValidity()) {
        form.reportValidity();
        return;
      }

      const target = new URL(form.action, window.location.href);
      if (target.origin !== window.location.origin) return;
      // Native GET submission replaces the action's query with form fields.
      target.search = "";

      event.preventDefault();
      active?.abort();
      const controller = new AbortController();
      active = controller;
      const id = ++generation;

      // A unique request element lets us distinguish events from concurrent
      // requests even when they share the same form and patch targets.
      const requestElement = document.createElement("span");
      requestElement.hidden = true;
      form.append(requestElement);
      let patched = false;
      let canonical;
      let failed = false;

      const onFetch = (event) => {
        const detail = event.detail;
        if (detail?.el !== requestElement) return;
        if (detail.type === "datastar-patch-elements") {
          patched = true;
          uncommittedPatch = true;
        }
        if (detail.type === "error" || detail.type === "retries-failed") failed = true;
        if (detail.type === "datastar-patch-signals") {
          try {
            const payload = JSON.parse(detail.argsRaw.signals);
            if (payload && own(payload, canonicalSignal)) {
              canonical = canonicalPath(payload[canonicalSignal], form);
            }
          } catch {
            failed = true;
          }
        }
      };

      document.addEventListener("datastar-fetch", onFetch);
      if (status) status.textContent = "Loading…";

      const run = async () => {
        try {
          await actions.get(
            { el: requestElement, evt: event, error, cleanups: new Map() },
            target.pathname,
            {
              contentType: "form",
              requestCancellation: controller,
              retry: "never",
              // Datastar v1.0.4 retries transport exceptions even with retry:'never'.
              // A finite GET must fail immediately instead of replaying partial patches.
              retryMaxCount: 0,
              openWhenHidden: true,
            },
          );

          if (!attached || controller.signal.aborted || id !== generation) return;
          if (failed || !patched || !canonical) {
            throw new Error("Missing a successful patch and canonical URL");
          }
          const previous = window.location.pathname + window.location.search;
          if (canonical !== previous) {
            window.history.pushState(window.history.state, "", canonical);
          }
          syncRouteTargets(canonical);
          // At this point all fragments and their canonical URL are committed.
          uncommittedPatch = false;
          if (status) status.textContent = "";
        } catch (cause) {
          if (!attached || controller.signal.aborted || id !== generation) return;
          if (uncommittedPatch) {
            // A rejected/failed request may have zero patches itself, but an
            // aborted predecessor could already have patched server-owned DOM.
            // Restore the last committed URL's full SSR document in either case.
            // Superseded/aborted requests must never reload the newer view.
            window.location.reload();
            return;
          }
          if (status) status.textContent = "Could not update results. Try again or reload.";
          console.error("dsx-navigate:", cause);
        } finally {
          document.removeEventListener("datastar-fetch", onFetch);
          requestElement.remove();
          if (active === controller) active = undefined;
        }
      };
      activeTask = run();
    };

    form.addEventListener("submit", onSubmit);
    window.addEventListener("popstate", onPopstate);
    form.dataset.dsxNavigateActive = "true";
    return () => {
      attached = false;
      ++generation;
      active?.abort();
      form.removeEventListener("submit", onSubmit);
      window.removeEventListener("popstate", onPopstate);
      delete form.dataset.dsxNavigateActive;
    };
  },
});
