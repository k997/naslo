import { t } from "../i18n.ts";
import { promptDialog, promptDialogWithAlternative } from "../ui/prompt.ts";
import { ApiError, request, type RequestOptions } from "./client.ts";
import { decodePublicKeyOptions, serializeAssertionCredential } from "./passkey.ts";

export const REAUTH_PATH = "/api/v1/account/reauth";
export const REAUTH_HEADER = "X-Naslo-Reauth";

export class ReauthenticationCancelled extends Error {
  constructor() {
    super(t("reauth.cancelled"));
    this.name = "ReauthenticationCancelled";
  }
}

export function isReauthenticationCancelled(error: unknown): error is ReauthenticationCancelled {
  return error instanceof ReauthenticationCancelled;
}

/** The second-factor branch decision on a 401 (naslo-omjb): the contract
 * is the STABLE details.reason word the server attaches to the envelope —
 * prose is not a contract. The verbatim message match survives only as a
 * compatibility fallback for answers that predate the details channel. */
function isSecondFactorRequired(error: unknown): error is ApiError {
  return error instanceof ApiError && error.status === 401 &&
    (error.wire.details?.["reason"] === "second_factor_required" ||
      error.wire.message === "reauth: second factor required");
}

/** Send a sensitive mutation only after the current password or management
 * passkey, plus any currently required second factor, authorizes this intent.
 *
 * `ticketInBody` (naslo-soobf): present the ticket in the request BODY as
 * `reauth: {ticket}` instead of the X-Naslo-Reauth header. The split
 * deployment's Core→Manager proxy strips every X-Naslo-* header
 * (managerproxy.go header hygiene; the identity contract carries UID+Role
 * only), so any manager-plane sensitive verb would answer 428 forever with
 * the header slot — the coordinated face reads the body slot
 * (api.CoordinatedReauthEvidence, naslo-xhaq). The final leg's merge is a
 * FULL-body replacement of jsonBody: the intent projection the ticket was
 * minted for stays byte-equal (the coordination endpoint derives the same
 * projection from the verb's own fields). */
export async function requestSensitive<T>(
  path: string,
  options: RequestOptions,
  operation: string,
  target: string,
  intent: unknown,
  ticketInBody = false,
): Promise<T> {
  const prompt = await promptDialogWithAlternative({
    titleKey: "reauth.promptTitle",
    message: t("reauth.promptMessage"),
    labelKey: "reauth.passwordLabel",
    inputType: "password",
    alternativeKey: "reauth.passkeyAction",
  });
  let ticket: string;
  if (prompt.kind === "cancel") throw new ReauthenticationCancelled();
  if (prompt.kind === "alternative") {
    ticket = await issuePasskeyTicket(operation, target, intent, options);
  } else {
    const password = prompt.value;
    if (password === "") throw new ReauthenticationCancelled();

    const issue = (totp?: string) => request<{ ticket: string }>(REAUTH_PATH, {
      method: "POST",
      jsonBody: {
        operation,
        target,
        intent,
        password,
        ...(totp === undefined ? {} : { totp }),
      },
      ...(options.signal !== undefined ? { signal: options.signal } : {}),
      skip401Event: true,
    });

    try {
      ({ ticket } = await issue());
    } catch (error) {
      if (!isSecondFactorRequired(error)) {
        throw error;
      }
      const totp = await promptDialog({
        titleKey: "reauth.promptTitle",
        message: t("reauth.promptMessage"),
        labelKey: "reauth.factorLabel",
        inputType: "text",
      });
      if (totp === null || totp === "") throw new ReauthenticationCancelled();
      ({ ticket } = await issue(totp));
    }
  }

  if (ticketInBody) {
    return request<T>(path, {
      ...options,
      jsonBody: {
        ...(options.jsonBody as Record<string, unknown> | undefined),
        reauth: { ticket },
      },
      // The final leg's 401 is dominated by per-request ticket semantics —
      // an expired/already-consumed ticket answers 401 (reauth.go ledger
      // refusal) while the session itself stays alive, and the totp
      // enable/disable legs answer a wrong-code 401 the same way (totp.go
      // order adjudication). Session death on this leg surfaces in place
      // and the next armed request tears the shell down (NX-0455 exception
      // channel; same exemption as the issue legs above).
      skip401Event: true,
    });
  }
  return request<T>(path, {
    ...options,
    headers: { ...options.headers, [REAUTH_HEADER]: ticket },
    // The final leg's 401 is dominated by per-request ticket semantics —
    // an expired/already-consumed ticket answers 401 (reauth.go ledger
    // refusal) while the session itself stays alive, and the totp
    // enable/disable legs answer a wrong-code 401 the same way (totp.go
    // order adjudication). Session death on this leg surfaces in place
    // and the next armed request tears the shell down (NX-0455 exception
    // channel; same exemption as the issue legs above).
    skip401Event: true,
  });
}

interface ManagementPasskeyOptions {
  attemptId: string;
  options: { publicKey: Record<string, unknown> };
}

async function issuePasskeyTicket(
  operation: string,
  target: string,
  intent: unknown,
  opts: RequestOptions,
): Promise<string> {
  const challenge = await request<ManagementPasskeyOptions>(`${REAUTH_PATH}/passkey/options`, {
    method: "POST",
    jsonBody: { operation, target, intent },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
  const credential = await navigator.credentials.get({
    publicKey: decodePublicKeyOptions(challenge.options.publicKey) as PublicKeyCredentialRequestOptions,
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
  });
  if (credential === null || !(credential instanceof PublicKeyCredential)) {
    throw new DOMException("the authenticator returned no credential", "NotAllowedError");
  }
  const verify = (totp?: string) => request<{ ticket: string }>(`${REAUTH_PATH}/passkey/verify`, {
    method: "POST",
    jsonBody: {
      attemptId: challenge.attemptId,
      credential: serializeAssertionCredential(credential),
      ...(totp === undefined ? {} : { totp }),
    },
    ...(opts.signal !== undefined ? { signal: opts.signal } : {}),
    skip401Event: true,
  });
  try {
    return (await verify()).ticket;
  } catch (error) {
    if (!isSecondFactorRequired(error)) {
      throw error;
    }
    const totp = await promptDialog({
      titleKey: "reauth.promptTitle",
      message: t("reauth.promptMessage"),
      labelKey: "reauth.factorLabel",
      inputType: "text",
    });
    if (totp === null || totp === "") throw new ReauthenticationCancelled();
    return (await verify(totp)).ticket;
  }
}
