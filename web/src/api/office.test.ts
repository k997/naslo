/*
 * ONLYOFFICE editing-session wire pin (naslo-wsgw7). The session face
 * lives on the CORE transport (contentd serves /api/v1/office/*).
 * Assertions bind wire facts only: path, method, CSRF header, the
 * verbatim pass-through of editor config + token, typed refusal
 * passthrough. internal/api/office.go is the single source of truth.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  OFFICE_SESSION_PATH,
  createOfficeSession,
  type OfficeSessionResponse,
} from "./office.ts";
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

const SESSION_RESPONSE: OfficeSessionResponse = {
  apiScriptUrl: "http://ds.example/web-apps/apps/api/documents/api.js",
  editor: {
    documentType: "word",
    document: {
      fileType: "docx",
      key: "d8f8c0aa5d1f4e2b9c3a7b6d5e4f1029",
      title: "test.docx",
      url: "http://naslo-host.invalid/api/v1/office/doc?ot=otok-ofc1",
      permissions: { edit: true },
    },
    editorConfig: {
      callbackUrl: "http://naslo-host.invalid/api/v1/office/callback?ot=otok-ofc1",
      lang: "zh-CN",
      mode: "edit",
    },
  },
  token: "eyJhbGciOiJIUzI1NiJ9.eyJkb2N1bWVudCI6e319.sig",
  documentServerVersion: "10.0.0.169",
};

describe("office session wire (naslo-wsgw7)", () => {
  it("creates a session over the core-plane route with the root-relative path", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, SESSION_RESPONSE));
    const res = await createOfficeSession({ rootId: "spc-1", path: "docs/test.docx", lang: "zh-CN" });
    const { url, init } = lastCall();
    expect(url).toBe(OFFICE_SESSION_PATH);
    expect(OFFICE_SESSION_PATH).toBe("/api/v1/office/session");
    expect(init.method).toBe("POST");
    expect((init.headers as Record<string, string>)[CSRF_HEADER_NAME]).toBe("csrf-abc-123");
    expect(JSON.parse(String(init.body))).toEqual({ rootId: "spc-1", path: "docs/test.docx", lang: "zh-CN" });
    // 应答逐字透传(前端不再加工):config + token 原样到达。
    expect(res.apiScriptUrl).toBe(SESSION_RESPONSE.apiScriptUrl);
    expect(res.editor.document.key).toBe(SESSION_RESPONSE.editor.document.key);
    expect(res.editor.editorConfig.callbackUrl).toContain("/api/v1/office/callback?ot=");
    expect(res.token).toBe(SESSION_RESPONSE.token);
    expect(res.documentServerVersion).toBe("10.0.0.169");
  });

  it("omits lang when absent", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(200, SESSION_RESPONSE));
    await createOfficeSession({ rootId: "spc-1", path: "a.xlsx" });
    expect(JSON.parse(String(lastCall().init.body))).toEqual({ rootId: "spc-1", path: "a.xlsx" });
  });

  it("passes typed refusals through verbatim", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(409, {
      error: { code: "DEPENDENCY_BLOCKED", message: "office: no document server is connected; connect one in Settings" },
    }));
    const err = await createOfficeSession({ rootId: "spc-1", path: "a.docx" }).then(
      () => null,
      (e: unknown) => e,
    );
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("DEPENDENCY_BLOCKED");
    expect((err as ApiError).status).toBe(409);
  });

  it("passes UNSUPPORTED through for formats outside the engine vocabulary", async () => {
    fetchMock.mockResolvedValueOnce(jsonResponse(422, {
      error: { code: "UNSUPPORTED", message: "office: this format has no document server editing session" },
    }));
    const err = await createOfficeSession({ rootId: "spc-1", path: "a.txt" }).then(
      () => null,
      (e: unknown) => e,
    );
    expect((err as ApiError).code).toBe("UNSUPPORTED");
  });
});
