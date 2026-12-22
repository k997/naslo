/*
 * Notification-channels wire-pin tests (naslo-jaq). Every assertion pins
 * ONE wire fact against internal/api/notify_channels.go — the Go file is
 * the contract:
 *
 *  - route: GET /api/v1/notification-channels, session-gated;
 *  - the answer is {channels: string[]} — the registry's registration
 *    NAMES verbatim (credentials never cross this face); an empty
 *    registry arrives as [] (never null);
 *  - GET is safe: no CSRF header, no Idempotency-Key, no request body;
 *  - typed refusals pass through verbatim, never retried here.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { NOTIFICATION_CHANNELS_PATH, listNotificationChannels } from "./notificationChannels.ts";
import { CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "./client.ts";

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function lastCall(): { url: string; init: RequestInit } {
  const last = fetchMock.mock.calls[fetchMock.mock.calls.length - 1];
  if (last === undefined) throw new Error("no fetch call recorded");
  return { url: String(last[0]), init: last[1] as RequestInit };
}

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock);
  fetchMock.mockReset();
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-abc-123`;
});

afterEach(() => {
  vi.unstubAllGlobals();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0`;
});

describe("notification channels wire pin", () => {
  it("GETs /api/v1/notification-channels and decodes the names verbatim", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { channels: ["push", "smtp", "webhook"] }));
    const res = await listNotificationChannels();
    const { url, init } = lastCall();
    expect(NOTIFICATION_CHANNELS_PATH).toBe("/api/v1/notification-channels"); // route literal
    expect(url).toBe(NOTIFICATION_CHANNELS_PATH);
    expect(init.method).toBe("GET");
    expect((init.headers as Record<string, string>)[CSRF_HEADER_NAME]).toBeUndefined();
    expect(init.body).toBeUndefined();
    expect(res).toEqual({ channels: ["push", "smtp", "webhook"] });
  });

  it("keeps the empty registry as [] (never null)", async () => {
    fetchMock.mockImplementation(async () => jsonResponse(200, { channels: [] }));
    const res = await listNotificationChannels();
    expect(res.channels).toEqual([]);
  });

  it("surfaces a typed refusal verbatim", async () => {
    fetchMock.mockImplementation(async () =>
      jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "notification channels: session required" } }),
    );
    await expect(listNotificationChannels()).rejects.toMatchObject({
      code: "UNAUTHORIZED",
      message: "notification channels: session required",
    });
  });
});
