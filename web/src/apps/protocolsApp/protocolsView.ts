/*
 * Protocols tab view (naslo-mn89) — the composition of the three
 * protocol planes over their api clients (internal/api/sharing_ftpsftp.go
 * / sharing_gerbera.go / s3gateway.go; the wire is pinned in the api
 * tests, the planes render).
 *
 * Placement rationale (architecture.md §11.1 naslo-zrco): the management
 * IA is Category → Resource List → Detail/Configuration with the
 * Settings tab as the Category; Protocols joins the same family as
 * Storage/Users (Settings tabs, not standalone launcher apps). qna/02
 * F1 (:485): official integrated backends share ONE surface with their
 * source/integration relationship NAMED — every plane's header names
 * its backend product verbatim (SFTPGo / Gerbera / S3 gateway).
 *
 * 实例内部化 (naslo-mu545): the tab mounts the planes, and each plane
 * resolves its provider's registered backend itself (GET
 * /api/v1/sharing/instances, admin-gated) and observes the first one on
 * mount — the operator enters nothing. A single backend renders no
 * control at all; several render one minimal "Backend N" select. uids,
 * creation words and identity states never render. The registry list is a
 * fact, not a discovery: external/unregistered backends are never listed.
 * Whether the per-backend routes are wired depends on the deployment's
 * assembly: where they are mounted an unknown uid answers typed NOT_FOUND,
 * and where they are not — or where no backend is registered at all — the
 * plane itself renders the capability empty state instead of a form that
 * can only fail (naslo-ipkw7.5 — the tab still mounts all three planes
 * unconditionally; absence is a per-plane fact it learns from the first
 * observation).
 */
import { el } from "../../ui/dom.ts";
import { pageHeader } from "../../ui/pageHeader.ts";
import { renderFtpsftpPlane } from "./ftpsftpPlane.ts";
import { renderGerberaPlane } from "./gerberaPlane.ts";
import { renderS3GatewayPlane } from "./s3gatewayPlane.ts";

/** Renders the Protocols tab into `root` (fresh on tab switch / locale
 * change; the caller owns the node). */
export function renderProtocolsView(root: HTMLElement): void {
  const view = el("div", { "data-testid": "protocols-view" });
  const head = pageHeader("protocols.title", {
    descriptionKey: "protocols.description",
  });
  // pageHeader has no heading-testid option; the historical anchor lives.
  head.querySelector("h3")?.setAttribute("data-testid", "protocols-title");
  view.append(head);
  // Each plane is self-contained (its own state, reads and write loops)
  // and owns its host node EXCLUSIVELY (a plane render starts with
  // replaceChildren on its host) — so each gets its own wrapper here.
  const ftpsftpHost = el("div");
  renderFtpsftpPlane(ftpsftpHost);
  view.append(ftpsftpHost);
  const gerberaHost = el("div");
  renderGerberaPlane(gerberaHost);
  view.append(gerberaHost);
  const s3gatewayHost = el("div");
  renderS3GatewayPlane(s3gatewayHost);
  view.append(s3gatewayHost);

  root.replaceChildren(view);
}
