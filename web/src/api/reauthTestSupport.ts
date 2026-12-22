import { vi } from "vitest";
import { REAUTH_PATH } from "./reauth.ts";

/** Keep existing API/view tests focused on their mutation wire while the
 * reauthentication endpoints have their own contract tests. */
export function stubReauthTransport(
  nextFetch: (input: unknown, init?: RequestInit) => Promise<Response>,
): void {
  vi.stubGlobal("fetch", (input: unknown, init?: RequestInit) => {
    if (String(input) === REAUTH_PATH) {
      return Promise.resolve(new Response(JSON.stringify({ ticket: "a".repeat(64) }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      }));
    }
    return nextFetch(input, init);
  });
}
