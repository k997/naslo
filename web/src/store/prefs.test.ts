/*
 * Prefs sync store tests (naslo-6sw6). The contract under test:
 *
 *  - loadPrefs(): server read applies over the three stores and
 *    reports source:"server"; ANY failure (401 unauthenticated, 5xx,
 *    transport) keeps localStorage truth and reports source:"local" —
 *    the fallback is never disguised as a sync;
 *  - savePrefs(): debounced — rapid changes collapse into ONE PUT
 *    carrying the merged patch; a refused PUT is not retried (the
 *    local stores remain authoritative);
 *  - installPrefsSync(): store changes drive saves; values applied
 *    during loadPrefs() do NOT echo a save; absent patches send only
 *    the changed fields.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  flushPrefs,
  installPrefsSync,
  loadPrefs,
  localPrefs,
  prefsSyncStore,
  PREFS_SAVE_DEBOUNCE_MS,
  resetPrefsSyncForTests,
  savePrefs,
} from "./prefs.ts";
import { languageStore } from "../i18n.ts";
import { themeStore } from "../theme.ts";
import { shortcutsEnabledStore } from "../shortcuts/shortcuts.ts";

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  localStorage.clear();
  languageStore.getState().setLocale("en");
  themeStore.getState().setTheme("light");
  shortcutsEnabledStore.getState().setEnabled(true);
  resetPrefsSyncForTests();
});

afterEach(() => {
  resetPrefsSyncForTests();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("loadPrefs", () => {
  it("applies server values over the stores and reports source server", async () => {
    fetchMock.mockResolvedValue(
      jsonResponse(200, { locale: "zh", theme: "dark", shortcutsEnabled: false }),
    );
    const snap = await loadPrefs();
    expect(snap).toEqual({ locale: "zh", theme: "dark", shortcutsEnabled: false, source: "server" });
    // 写后必观察: the stores actually hold the server values.
    expect(languageStore.getState().locale).toBe("zh");
    expect(themeStore.getState().theme).toBe("dark");
    expect(shortcutsEnabledStore.getState().enabled).toBe(false);
  });

  it("falls back to localStorage truth and reports source local on 401", async () => {
    languageStore.getState().setLocale("zh");
    fetchMock.mockResolvedValue(
      jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "account: session required" } }),
    );
    const snap = await loadPrefs();
    expect(snap).toEqual({ locale: "zh", theme: "light", shortcutsEnabled: true, source: "local" });
    // The failed read never touched the stores.
    expect(languageStore.getState().locale).toBe("zh");
  });

  it("falls back honestly on a 5xx / transport failure", async () => {
    fetchMock.mockResolvedValue(
      jsonResponse(500, { error: { code: "INTERNAL", message: "boom" } }),
    );
    const snap = await loadPrefs();
    expect(snap.source).toBe("local");
    expect(snap).toEqual({ ...localPrefs(), source: "local" });
  });

  it("never rejects: a throwing fetch resolves as the local snapshot", async () => {
    fetchMock.mockRejectedValue(new TypeError("network down"));
    const snap = await loadPrefs();
    expect(snap.source).toBe("local");
  });
});

describe("savePrefs + installPrefsSync", () => {
  it("collapses rapid changes into one debounced PUT with the merged patch", async () => {
    fetchMock.mockResolvedValue(
      jsonResponse(200, { locale: "zh", theme: "dark", shortcutsEnabled: false }),
    );
    installPrefsSync();
    themeStore.getState().setTheme("dark");
    await vi.advanceTimersByTimeAsync(PREFS_SAVE_DEBOUNCE_MS / 2);
    languageStore.getState().setLocale("zh");
    shortcutsEnabledStore.getState().setEnabled(false);
    // Mid-window: nothing sent yet.
    expect(fetchMock).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(PREFS_SAVE_DEBOUNCE_MS);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe("/api/v1/account/preferences");
    expect(init.method).toBe("PUT");
    expect(JSON.parse(String(init.body))).toEqual({
      locale: "zh",
      theme: "dark",
      shortcutsEnabled: false,
    });
  });

  it("flushPrefs sends an armed patch immediately (desktop teardown keeps the last change)", async () => {
    fetchMock.mockResolvedValue(
      jsonResponse(200, { locale: "zh", theme: "dark", shortcutsEnabled: false }),
    );
    savePrefs({ theme: "dark" });
    await vi.advanceTimersByTimeAsync(PREFS_SAVE_DEBOUNCE_MS / 2);
    expect(fetchMock).not.toHaveBeenCalled(); // mid-window: still armed
    flushPrefs();
    expect(fetchMock).toHaveBeenCalledTimes(1); // sent NOW, not after the window
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe("/api/v1/account/preferences");
    expect(init.method).toBe("PUT");
    expect(JSON.parse(String(init.body))).toEqual({ theme: "dark" });
    // The disarmed timer must not double-send when the window expires.
    await vi.advanceTimersByTimeAsync(PREFS_SAVE_DEBOUNCE_MS * 2);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("flushPrefs with nothing armed sends no request", async () => {
    flushPrefs();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("does not echo a save for values applied during loadPrefs", async () => {
    fetchMock.mockResolvedValue(
      jsonResponse(200, { locale: "zh", theme: "dark", shortcutsEnabled: false }),
    );
    installPrefsSync();
    await loadPrefs();
    await vi.advanceTimersByTimeAsync(PREFS_SAVE_DEBOUNCE_MS * 2);
    // Only the GET happened; no echo PUT.
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect((fetchMock.mock.calls[0] as [string, RequestInit])[1].method).toBe("GET");
  });

  it("does not retry a refused PUT (local stores stay authoritative)", async () => {
    fetchMock.mockResolvedValue(
      jsonResponse(422, { error: { code: "SCHEMA_INVALID", message: "refused" } }),
    );
    savePrefs({ theme: "dark" });
    await vi.advanceTimersByTimeAsync(PREFS_SAVE_DEBOUNCE_MS);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(PREFS_SAVE_DEBOUNCE_MS * 5);
    expect(fetchMock).toHaveBeenCalledTimes(1); // no blind retry
    // localStorage truth is untouched by the failed sync.
    expect(themeStore.getState().theme).toBe("light");
    expect(localStorage.getItem("naslo.theme")).toBe("light");
  });

  it("sends only the patch fields it was given", async () => {
    fetchMock.mockResolvedValue(
      jsonResponse(200, { locale: "en", theme: "light", shortcutsEnabled: true }),
    );
    savePrefs({ shortcutsEnabled: false });
    await vi.advanceTimersByTimeAsync(PREFS_SAVE_DEBOUNCE_MS);
    expect(JSON.parse(String((fetchMock.mock.calls[0] as [string, RequestInit])[1].body))).toEqual({
      shortcutsEnabled: false,
    });
  });

  it("flags the sync store stale on a refused PUT and stands it down on the next success (naslo-d2up)", async () => {
    expect(prefsSyncStore.getState().stale).toBe(false);
    fetchMock.mockResolvedValueOnce(
      jsonResponse(422, { error: { code: "SCHEMA_INVALID", message: "refused" } }),
    );
    savePrefs({ theme: "dark" });
    await vi.advanceTimersByTimeAsync(PREFS_SAVE_DEBOUNCE_MS);
    // The drift is VISIBLE: the settings page reads this flag to render
    // the unsynced notice — a refused save is never silent.
    expect(prefsSyncStore.getState().stale).toBe(true);
    // No auto retry (the no-blind-retry leg above pins the call count);
    // the flag alone carries the failure meanwhile.
    await vi.advanceTimersByTimeAsync(PREFS_SAVE_DEBOUNCE_MS * 5);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(prefsSyncStore.getState().stale).toBe(true);

    // The next change re-drives the PUT; its success stands the notice
    // down.
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { locale: "en", theme: "dark", shortcutsEnabled: true }),
    );
    savePrefs({ theme: "light" });
    await vi.advanceTimersByTimeAsync(PREFS_SAVE_DEBOUNCE_MS);
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(prefsSyncStore.getState().stale).toBe(false);
  });
});
