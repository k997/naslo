/*
 * Wire-pin unit tests for the nine-state vocabulary (issue naslo-6xx.10).
 * Contract source: docs/integrated-apps/README.md §9:223-239 (nine-state
 * table + line 239 presentation discipline); wire shape pinned against
 * internal/api/media_test.go:583 and photos_test.go:701 (the envelope
 * {"error":{code,message,details}} with the word riding details.mediaError
 * / details.photosError) and the errs code table (internal/errs/errs.go).
 */
import { describe, expect, it } from "vitest";
import { ApiError } from "./client.ts";
import {
  INTEGRATED_APP_DETAIL_KEYS,
  INTEGRATED_APP_STATES,
  INTEGRATED_APP_STATE_CODES,
  integratedAppStateFromDetails,
  integratedAppStateOf,
  type IntegratedAppState,
} from "./integratedApps.ts";

function apiError(status: number, code: string, message: string, details?: Record<string, string>): ApiError {
  return new ApiError(status, {
    code: code as ApiError["code"],
    message,
    ...(details !== undefined ? { details } : {}),
  });
}

describe("vocabulary", () => {
  it("declares exactly the nine README §9 states, in table order", () => {
    expect([...INTEGRATED_APP_STATES]).toEqual([
      "backend_unavailable",
      "backend_auth_invalid",
      "mapping_missing",
      "permission_denied",
      "library_unavailable",
      "backend_contract_mismatch",
      "operation_uncertain",
      "resource_expired",
      "configuration_drift",
    ]);
  });

  it("mirrors the errs wire code per state (lockstep with the Go table)", () => {
    // DEPENDENCY_BLOCKED: backend_unavailable/backend_auth_invalid/
    // backend_contract_mismatch/configuration_drift; NOT_FOUND:
    // mapping_missing/library_unavailable/resource_expired;
    // PERMISSION_DENIED; OPERATION_UNCERTAIN.
    const dependency: IntegratedAppState[] = [
      "backend_unavailable",
      "backend_auth_invalid",
      "backend_contract_mismatch",
      "configuration_drift",
    ];
    const notFound: IntegratedAppState[] = ["mapping_missing", "library_unavailable", "resource_expired"];
    for (const s of dependency) expect(INTEGRATED_APP_STATE_CODES[s]).toBe("DEPENDENCY_BLOCKED");
    for (const s of notFound) expect(INTEGRATED_APP_STATE_CODES[s]).toBe("NOT_FOUND");
    expect(INTEGRATED_APP_STATE_CODES["permission_denied"]).toBe("PERMISSION_DENIED");
    expect(INTEGRATED_APP_STATE_CODES["operation_uncertain"]).toBe("OPERATION_UNCERTAIN");
  });

  it("carries one details key per product", () => {
    expect(INTEGRATED_APP_DETAIL_KEYS.media).toBe("mediaError");
    expect(INTEGRATED_APP_DETAIL_KEYS.photos).toBe("photosError");
  });
});

describe("integratedAppStateFromDetails", () => {
  it("parses the media word from details.mediaError", () => {
    expect(integratedAppStateFromDetails("media", { mediaError: "resource_expired" })).toBe("resource_expired");
    expect(integratedAppStateFromDetails("media", { mediaError: "configuration_drift" })).toBe("configuration_drift");
  });

  it("parses the photos word from details.photosError", () => {
    expect(integratedAppStateFromDetails("photos", { photosError: "mapping_missing" })).toBe("mapping_missing");
  });

  it("returns null on missing details, missing key, or a word outside the closed set", () => {
    expect(integratedAppStateFromDetails("media", undefined)).toBeNull();
    expect(integratedAppStateFromDetails("media", {})).toBeNull();
    // The photos word must not leak into the media product's parse.
    expect(integratedAppStateFromDetails("media", { photosError: "mapping_missing" })).toBeNull();
    expect(integratedAppStateFromDetails("media", { mediaError: "something_else" })).toBeNull();
  });
});

describe("integratedAppStateOf", () => {
  it("reads the word from an ApiError's decoded envelope", () => {
    const err = apiError(404, "NOT_FOUND", "media resource ticket is unknown or expired", {
      mediaError: "resource_expired",
    });
    expect(integratedAppStateOf("media", err)).toBe("resource_expired");
  });

  it("answers null for non-ApiError throwables (no word, no invention)", () => {
    expect(integratedAppStateOf("photos", new Error("transport down"))).toBeNull();
    expect(integratedAppStateOf("photos", "boom")).toBeNull();
  });

  it("answers null when the envelope carries no state word", () => {
    const err = apiError(403, "PERMISSION_DENIED", "api: CSRF validation failed");
    expect(integratedAppStateOf("media", err)).toBeNull();
  });
});
