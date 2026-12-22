/*
 * Core Settings — Official integrations view (naslo-kdisy).
 *
 * Why this view exists: connecting a user-run Jellyfin/Immich instance is a
 * CORE capability. The two connect routes are mounted by contentd itself
 * (internal/contentcore/wiring.go:1449 over internal/api/officialconnect.go
 * :119-120, admin-gated), api/officialConnect.ts states the same at the
 * transport level ("connecting a user-run instance never touches the
 * Manager"), and docs/integrated-apps/README.md §4.1 path (a) spells out
 * that this path needs no Docker, no Manager and no re-initialization. The
 * UI entry, however, lived only inside the pre-unification manager
 * settings host's Apps tab (officialConnectSection.ts ← appsView.ts), and
 * that whole app was pruned on a Core-only deployment (apps/registry.ts
 * moduleSeesApp requires manager.installed && permitted && available). The
 * product therefore offered no way at all to connect an instance on the
 * deployment form that most needs it — the same split aftermath as
 * naslo-e5td's storage entry.
 *
 * Deployment gate: this tab renders ONLY when the deployment POSITIVELY
 * reports no installed manager (manager.installed === false) — the exact
 * coreStorageTabVisible predicate (settingsApp.ts). A Core+Manager
 * deployment keeps its single entry in the manager host's Apps tab; a
 * second one here would be a duplicate. An unread/absent manager row hides
 * this tab (fail-closed: an unproven Core-only claim never opens a second
 * surface, and nothing is lost while the answer is pending).
 *
 * Scope — exactly the connect path (a), nothing more: baseUrl + username +
 * password per integration, POSTed to the Core face. Managed INSTALL (path
 * b, /api/v1/apps/official/{kind}/install) stays the Manager's job and is
 * deliberately absent here — no dead control, no disguised failure. The
 * view says so in a scope note.
 *
 * The connect forms themselves are the SHARED section (officialConnectSection)
 * the manager host also mounts: one implementation, one wire contract, one
 * set of testids (apps-official-connect-*). The `apps` list it takes is the
 * MANAGER-side ledger used only for the "a managed install already exists"
 * hint; on a Core-only deployment there is no apps ledger at all, so this
 * view passes an empty list — the hint stays hidden and the server's typed
 * refusal remains the authority (exactly-one-instance policy).
 *
 * Authorization: the tab is admin-gated in settingsApp.ts's ADMIN_TABS
 * (every connect route is admin behind the session gate); the backend gate
 * stays the authority — this is the visibility leg of §11.1 only.
 */
import { t } from "../../i18n.ts";
import { pageHeader } from "../../ui/pageHeader.ts";
import { renderOfficialConnectSection } from "./officialConnectSection.ts";
import { el } from "../../ui/dom.ts";

/** Renders the Core-only official-integrations view into `root`. */
export function renderIntegrationsView(root: HTMLElement): void {
  root.replaceChildren();
  root.append(pageHeader("settings.integrations.title", { testid: "settings-integrations" }));
  root.append(el("p", {
    class: "settings-scope",
    "data-testid": "settings-integrations-scope",
    "data-i18n": "settings.integrations.scope",
  }, t("settings.integrations.scope")));
  // Empty apps list: this deployment has no manager apps ledger (the list
  // only drives the "managed install already registered" hint, which cannot
  // hold here). Connection success is shown from the 201 answer itself.
  root.append(renderOfficialConnectSection([]));
}
