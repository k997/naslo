/*
 * SPA bootstrap (issue naslo-53j.3): the single entry point is the
 * router's mountApp — the page shown is decided by probing the setup
 * state on the server (session + wizard completion), NOT by
 * location.pathname. "/login" keeps one direct-jump behavior for
 * tests/manual use: it mounts the sign-in page without the probe, and a
 * successful sign-in from there still continues through the router's
 * probe-driven navigation (mountApp's initialRoute option).
 */
import "./styles/tokens.css";
import "./styles/base.css";
import { mountApp } from "./router.ts";
import { setDocumentLang, languageStore } from "./i18n.ts";
import { themeStore, applyTheme } from "./theme.ts";

let app: { destroy(): void } | null = null;

function mount(): void {
  const container = document.getElementById("app");
  if (container === null) return;
  app?.destroy();
  app = mountApp(container, location.pathname === "/login" ? { initialRoute: "login" } : {});
  setDocumentLang(languageStore.getState().locale);
  // Boot-time theme application: the persisted choice reaches
  // <html data-theme> on every entry (the index.html bootstrap already
  // set the built-in base pre-paint; this re-resolves through the
  // registry — base + alias overrides — once it is loaded). The desktop
  // mounts directly, not via the login page that also applies it.
  applyTheme(themeStore.getState().theme);
}

languageStore.subscribe(() => {
  setDocumentLang(languageStore.getState().locale);
});

themeStore.subscribe(() => {
  applyTheme(themeStore.getState().theme);
});

mount();
