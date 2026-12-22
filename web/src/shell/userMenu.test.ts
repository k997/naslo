/*
 * User menu tests (naslo-zy54). Bindings follow the repo test contract:
 * assertions bind data-testid, expected copy comes from the i18n catalog
 * (en), wire facts come from stubbed fetch answers. The logout leg pins
 * the FULL semantics the ticket names: POST /api/v1/logout → 204 → the
 * global 401 event fires (the router's teardown-to-login mechanism,
 * already pinned in router.test.ts) — and the refusal legs pin the §I.2
 * in-place presentation with no 401 event.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mountUserMenu } from "./userMenu.ts";
import { LOGOUT_PATH } from "../api/auth.ts";
import {
  CSRF_COOKIE_NAME,
  CSRF_HEADER_NAME,
  IDEMPOTENCY_HEADER_NAME,
  on401,
} from "../api/client.ts";
import { languageStore, t } from "../i18n.ts";

const fetchMock = vi.fn<(url: unknown, init?: unknown) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function noContent(): Response {
  return new Response(null, { status: 204 });
}

function flushReal(): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, 0));
}

let handles: { destroy: () => void } | null = null;
let topBar: HTMLElement;
let shellRoot: HTMLElement;

function mount(): void {
  handles = mountUserMenu(topBar, shellRoot);
}

function byTestId<K extends HTMLElement = HTMLElement>(testid: string): K {
  const node = document.querySelector<K>(`[data-testid="${testid}"]`);
  if (node === null) throw new Error(`missing [data-testid="${testid}"]`);
  return node;
}

/** Drains the Zag machines' queueMicrotask-settled state (naslo-3zgw). */
async function flushMachines(): Promise<void> {
  await Promise.resolve();
  await Promise.resolve();
}

async function openPanel(): Promise<void> {
  byTestId("usermenu-button").click();
  await flushMachines();
}

let unauthorizedEvents = 0;
let unsub401: (() => void) | null = null;

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
  localStorage.clear();
  languageStore.getState().setLocale("en");
  unauthorizedEvents = 0;
  unsub401 = on401(() => {
    unauthorizedEvents += 1;
  });
  document.body.innerHTML = "";
  topBar = document.createElement("header");
  shellRoot = document.createElement("div");
  document.body.append(topBar, shellRoot);
});

afterEach(() => {
  handles?.destroy();
  handles = null;
  unsub401?.();
  unsub401 = null;
  vi.unstubAllGlobals();
  document.body.innerHTML = "";
});

describe("user menu — wire pins (internal/api/logout.go)", () => {
  it("pins the logout path against the Go route literal", () => {
    expect(LOGOUT_PATH).toBe("/api/v1/logout");
  });

  it("signs out over POST /api/v1/logout (CSRF echo, idempotency key) and fires the global 401 event on the 204", async () => {
    fetchMock.mockImplementation(async (url: unknown, initArg?: unknown) => {
      const init = initArg as RequestInit | undefined;
      if (url === LOGOUT_PATH && init?.method === "POST") return noContent();
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: `userMenu.test: no route for ${String(url)}` } });
    });
    mount();
    await openPanel();

    byTestId("usermenu-logout").click();
    await flushReal();

    // One POST to the logout face; the 204 is not decorated.
    const logoutCalls = fetchMock.mock.calls.filter(
      ([url, initArg]) => {
        const init = initArg as RequestInit | undefined;
        return url === LOGOUT_PATH && (init?.method ?? "GET") === "POST";
      },
    );
    expect(logoutCalls).toHaveLength(1);
    const headers = (logoutCalls[0]?.[1] as RequestInit | undefined)?.headers as Record<string, string>;
    expect(headers[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(typeof headers[IDEMPOTENCY_HEADER_NAME]).toBe("string");

    // The ticket's landing-login mechanism: the 204 fires the global 401
    // event exactly once (the router's on401 handler tears the desktop
    // down and mounts login — router.test.ts pins that leg).
    expect(unauthorizedEvents).toBe(1);
    // No refusal rendered: the teardown is the answer, not an error.
    expect(document.querySelector('[data-testid="usermenu-logout-refusal"]')).toBeNull();
  });
});

describe("user menu — structure and presentation", () => {
  it("mounts a quiet top-bar entry whose accessible name comes from the catalog", () => {
    mount();
    const button = byTestId("usermenu-button");
    expect(button).toBeInstanceOf(HTMLButtonElement);
    expect(button.getAttribute("aria-label")).toBe(t("usermenu.button.aria"));
    expect(byTestId("usermenu-panel").hidden).toBe(true);
  });

  it("opens the panel with the catalog title, honest scope hint and the sign-out action", async () => {
    fetchMock.mockImplementation(async () => noContent());
    mount();
    await openPanel();
    const panel = byTestId("usermenu-panel");
    expect(panel.hidden).toBe(false);
    expect(byTestId("usermenu-title").textContent).toBe(t("usermenu.title"));
    expect(byTestId("usermenu-hint").textContent).toBe(t("usermenu.hint"));
    const action = byTestId<HTMLButtonElement>("usermenu-logout");
    expect(action).toBeInstanceOf(HTMLButtonElement);
    expect(action.textContent).toContain(t("usermenu.logout"));
    expect(action.disabled).toBe(false);
  });

  it("renders a typed refusal in place per §I.2 and re-arms the action, with NO 401 event", async () => {
    fetchMock.mockImplementation(async (url: unknown, initArg?: unknown) => {
      const init = initArg as RequestInit | undefined;
      if (url === LOGOUT_PATH && init?.method === "POST") {
        return jsonResponse(500, { error: { code: "INTERNAL", message: "api: revocation store failed" } });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: "no route" } });
    });
    mount();
    await openPanel();

    byTestId("usermenu-logout").click();
    await flushReal();

    // In-place refusal: localized line for the KNOWN code + folded raw
    // answer; the action re-arms (retry is the user's next click).
    const refusal = byTestId("usermenu-logout-refusal");
    expect(refusal.textContent).toContain(t("usermenu.error.INTERNAL"));
    expect(refusal.textContent).toContain("api: revocation store failed");
    expect(refusal.textContent).toContain("code: INTERNAL");
    expect(byTestId<HTMLButtonElement>("usermenu-logout").disabled).toBe(false);
    // A non-401 refusal is NOT session death.
    expect(unauthorizedEvents).toBe(0);
  });

  it("renders a code outside this face's map as the verbatim fallback (prefix + code — message)", async () => {
    fetchMock.mockImplementation(async (url: unknown, initArg?: unknown) => {
      const init = initArg as RequestInit | undefined;
      if (url === LOGOUT_PATH && init?.method === "POST") {
        // A declared code this menu maps no copy for: the §I.2 verbatim
        // fallback, never a masked or invented reason.
        return jsonResponse(409, { error: { code: "SNAPSHOT_UNSUPPORTED", message: "odd but verbatim" } });
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: "no route" } });
    });
    mount();
    await openPanel();

    byTestId("usermenu-logout").click();
    await flushReal();

    const refusal = byTestId("usermenu-logout-refusal");
    expect(refusal.textContent).toContain(t("usermenu.error.prefix"));
    expect(refusal.textContent).toContain("SNAPSHOT_UNSUPPORTED");
    expect(refusal.textContent).toContain("odd but verbatim");
    expect(unauthorizedEvents).toBe(0);
  });

  it("clears the refusal when the next attempt is armed", async () => {
    let answerInternal = true;
    fetchMock.mockImplementation(async (url: unknown, initArg?: unknown) => {
      const init = initArg as RequestInit | undefined;
      if (url === LOGOUT_PATH && init?.method === "POST") {
        return answerInternal
          ? jsonResponse(500, { error: { code: "INTERNAL", message: "boom" } })
          : noContent();
      }
      return jsonResponse(404, { error: { code: "NOT_FOUND", message: "no route" } });
    });
    mount();
    await openPanel();

    byTestId("usermenu-logout").click();
    await flushReal();
    expect(byTestId("usermenu-logout-refusal")).toBeTruthy();

    answerInternal = false;
    byTestId("usermenu-logout").click();
    await flushReal();
    // Retry succeeded → refusal gone, 401 event fired by the 204 leg.
    expect(document.querySelector('[data-testid="usermenu-logout-refusal"]')).toBeNull();
    expect(unauthorizedEvents).toBe(1);
  });
});
