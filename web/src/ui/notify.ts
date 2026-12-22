/*
 * Short notices (toast stack, issue naslo-53j.3): a top-right transient
 * stack on document.body, mounted lazily and idempotently so any module
 * can call notify() without owning the shell.
 *
 * Discipline (UIP + 53j.3 acceptance): the short notice is a SUPPLEMENT —
 * every error must ALSO be presented in place by the caller (the toast
 * can vanish; the in-place refusal cannot). The message is rendered
 * VERBATIM: it is server/product text, never catalog copy.
 *
 * Timing contract: info notices auto-dismiss after the timeout (default
 * 4s); error notices never auto-dismiss — an honest refusal stays until
 * the user dismisses it.
 */
import { t } from "../i18n.ts";
import { functionalIcon } from "./icons/index.ts";
import "./notify.css";

export type NotifyKind = "info" | "error";

export interface NotifyOptions {
  kind?: NotifyKind;
  timeoutMs?: number;
}

/** Default auto-dismiss for info notices. */
export const NOTIFY_DEFAULT_TIMEOUT_MS = 4000;

let seq = 0;

/** The (idempotent) toast region on document.body. Re-queried on every
 * call so a wiped document (tests, route swap) re-creates it. */
export function ensureNotifyRegion(): HTMLElement {
  const existing = document.querySelector<HTMLElement>('[data-testid="notify-region"]');
  if (existing !== null) return existing;
  const region = document.createElement("div");
  region.className = "notify-region";
  region.setAttribute("data-testid", "notify-region");
  region.setAttribute("role", "region");
  region.setAttribute("aria-live", "polite");
  region.setAttribute("aria-label", t("notify.region.label"));
  document.body.append(region);
  return region;
}

/** Shows one short notice. `message` renders verbatim (server refusals and
 * product data are not translated). Errors get role=alert and stay until
 * dismissed; info gets role=status and auto-dismisses. */
export function notify(message: string, opts: NotifyOptions = {}): void {
  const kind: NotifyKind = opts.kind ?? "info";
  const timeoutMs = opts.timeoutMs ?? NOTIFY_DEFAULT_TIMEOUT_MS;
  const region = ensureNotifyRegion();
  seq += 1;
  const n = seq;

  const item = document.createElement("div");
  item.className = "notify-item";
  item.setAttribute("data-testid", "notify-item");
  item.setAttribute("data-notify-id", String(n));
  item.setAttribute("role", kind === "error" ? "alert" : "status");
  item.setAttribute("data-kind", kind);

  const text = document.createElement("span");
  text.className = "notify-item-text";
  text.textContent = message;

  const close = document.createElement("button");
  close.type = "button";
  close.className = "notify-close";
  close.setAttribute("data-testid", `notify-close-${String(n)}`);
  close.setAttribute("aria-label", t("notify.close"));
  close.append(functionalIcon("close", { size: 14 }));

  const remove = (): void => {
    item.remove();
  };
  close.addEventListener("click", remove);

  item.append(text, close);
  region.append(item);

  // Errors never auto-dismiss: a refusal the user has not seen is not a
  // handled refusal (诚实呈现 — the toast supplements the in-place box).
  if (kind !== "error") {
    setTimeout(remove, timeoutMs);
  }
}
