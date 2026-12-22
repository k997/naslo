/*
 * Official-integration connect wire pin (naslo-l52m). The routes live on
 * the CORE transport (contentd serves /api/v1/integrations/*) — not the
 * manager plane: connecting a user-run instance never touches the
 * Manager. Assertions bind data-testid-free wire facts only: path,
 * method, CSRF header, body projection, typed refusal passthrough.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  OFFICIAL_CONNECT_IMMICH_PATH,
  OFFICIAL_CONNECT_JELLYFIN_PATH,
  connectOfficialImmich,
  connectOfficialJellyfin,
} from "./officialConnect.ts";
import { ApiError, CSRF_COOKIE_NAME, CSRF_HEADER_NAME } from "./client.ts";

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

type FetchCall = { url: string; init: RequestInit };

function lastCall(): FetchCall {
  const calls = fetchMock.mock.calls;
  const last = calls[calls.length - 1];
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
});

const CONNECT_RESPONSE = {
  instance: {
    appInstanceUid: "app-jellyfin-external",
    baseUrl: "http://naslo-host.invalid:8096",
    backendVersion: "12.1.0",
    supportedContract: "jellyfin-12.1",
  },
};

describe("official integrations connect wire (naslo-l52m)", () => {
  it("connects the user-run jellyfin instance over the core-plane route", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(201, CONNECT_RESPONSE));
    const res = await connectOfficialJellyfin({
      baseUrl: "http://naslo-host.invalid:8096",
      username: "operator",
      password: "s3cret",
    });
    const call = lastCall();
    // Core transport: the native path rides verbatim (no manager prefix).
    expect(call.url).toBe(OFFICIAL_CONNECT_JELLYFIN_PATH);
    expect(call.init.method).toBe("POST");
    // CSRF + a fresh idempotency key ride the mutation (client.ts
    // contract — the client generates one per mutation by default).
    expect((call.init.headers as Record<string, string>)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect((call.init.headers as Record<string, string>)["Idempotency-Key"]).toBeTruthy();
    // Body is exactly the request projection — no kind, no extra field.
    expect(JSON.parse(String(call.init.body))).toEqual({
      baseUrl: "http://naslo-host.invalid:8096",
      username: "operator",
      password: "s3cret",
    });
    expect(res.instance.appInstanceUid).toBe("app-jellyfin-external");
    expect(res.instance.backendVersion).toBe("12.1.0");
    expect(res.instance.supportedContract).toBe("jellyfin-12.1");
  });

  it("connects the user-run immich instance on its own path", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(201, {
      instance: {
        appInstanceUid: "app-immich-external",
        baseUrl: "http://naslo-host.invalid:2283",
        backendVersion: "3.2.4",
        supportedContract: "immich-3.2",
      },
    }));
    const res = await connectOfficialImmich({
      baseUrl: "http://naslo-host.invalid:2283",
      username: "operator@example.com",
      password: "s3cret",
    });
    const call = lastCall();
    expect(call.url).toBe(OFFICIAL_CONNECT_IMMICH_PATH);
    expect(JSON.parse(String(call.init.body))).toEqual({
      baseUrl: "http://naslo-host.invalid:2283",
      username: "operator@example.com",
      password: "s3cret",
    });
    expect(res.instance.supportedContract).toBe("immich-3.2");
  });

  it("passes the typed connect refusals through verbatim (already registered)", async () => {
    fetchMock.mockResolvedValueOnce(
      jsonResponse(409, {
        error: {
          code: "ALREADY_EXISTS",
          message:
            "a jellyfin integration instance is already registered; the media product resolves exactly one instance, so connecting another one is refused",
          details: { registered: "1" },
        },
      }),
    );
    const err = await connectOfficialJellyfin({
      baseUrl: "http://naslo-host.invalid:8096",
      username: "operator",
      password: "s3cret",
    }).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("ALREADY_EXISTS");
    expect((err as ApiError).wire.message).toContain("already registered");
  });
});
