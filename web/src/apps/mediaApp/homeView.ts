/*
 * Media Home view (§5.10 用户界面 "Media Home"):继续观看 (resume) /
 * 即将播出 (nextUp) / 最近添加 (latest) / 媒体库入口 grouped by
 * collectionType.
 *
 * Wire facts: GET /api/media/home returns the aggregate {libraries,
 * resume, latest} with Jellyfin state as the source of truth (§5.9,
 * media.go MediaHomeView); GET /api/media/libraries returns the user's
 * managed libraries WITH collectionType (the home aggregate's library
 * entries carry no type), so the sections join on libraryUid. Both reads
 * are required: a refusal on either renders in place, verbatim.
 *
 * NextUp row (naslo-6xx.35) is an INDEPENDENT read leg over
 * GET /api/media/nextup: a refusal renders in its own in-place box and
 * never takes the required aggregate rows down (诚实降级 — a failing
 * binge row is not a failing home). Zero items keep the row hidden.
 *
 * Content rows are horizontal poster strips (head + one scroll-snap row);
 * the library entries stay a grid of 16:9 cards.
 *
 * Section titles: movies/tvshows/music have catalog keys; any other
 * collectionType renders the server's string verbatim (product data).
 */
import { t, languageStore } from "../../i18n.ts";
import { el } from "../../ui/dom.ts";
import { errorBox, refuseOf } from "../../ui/refusal.ts";
import { functionalIcon } from "../../ui/icons/functionalIcons.ts";
import { fetchMediaHome, fetchMediaLibraries, fetchMediaNextUp, type MediaLibrary } from "../../api/media.ts";
import {
  showMediaFailureOrRefusalLayered,
  openAdminSurface,
  type MediaFailureRecovery,
} from "./errorStates.ts";
import { skeleton } from "../../ui/skeleton.ts";
import { createItemGrid } from "./itemGrid.ts";
import type { MediaViewContext } from "./mediaApp.ts";

export interface HomeViewHandle {
  teardown: () => void;
}

/** Fixed section order for the known collection types; unknown types
 * follow, rendered verbatim. */
const SECTION_ORDER = ["movies", "tvshows", "music"] as const;

function sectionTitle(collectionType: string): string {
  if (collectionType === "movies") return t("media.section.movies");
  if (collectionType === "tvshows") return t("media.section.tvshows");
  if (collectionType === "music") return t("media.section.music");
  return collectionType; // server vocabulary, product data, verbatim
}

/** Fills one in-place failure slot (naslo-6xx.10 discipline, upgraded
 * face): a nine-state word keeps the shared state presentation (verbatim
 * refusal + actionable reason + recovery entry — errorStates.ts); a
 * plain refusal gets the layered errorBox face (mapped human message +
 * suggested action lead, the verbatim line and its technical record
 * folded away — ui/refusal.ts). UIP: the server's verbatim answer is
 * always present, never rewritten. Read-path failures render IN PLACE
 * only: the box carries the verbatim answer and a retry — a toast would
 * duplicate the same refusal once per read leg and error toasts never
 * auto-dismiss (naslo-l0be acceptance). */
function showHomeFailure(
  err: unknown,
  slot: HTMLElement,
  rawTestid: string,
  idSuffix: string,
  recovery: MediaFailureRecovery,
): void {
  // Service-absent guidance leads where the generic errmap copy would
  // mislead (nothing is "deleted" — nothing was ever mounted).
  const refusal = refuseOf(err);
  if (refusal.code === "NOT_FOUND") {
    // naslo-qom4: the management recovery leg is role-pruned; without it
    // the honest absent-service copy stands alone (no dead 403 entry).
    if (recovery.openSettings === undefined) {
      slot.replaceChildren(errorBox(rawTestid, refusal, {
        rootClass: "media-capability-unavailable",
        rootRole: "status",
        messageKey: "media.capability.absent",
      }));
      return;
    }
    const manage = el("button", {
      type: "button",
      class: "media-error-recovery",
      "data-testid": `media-state-recovery-${idSuffix}`,
      "data-recovery": "openSettings",
      "data-i18n": "media.state.action.openSettings",
    }, t("media.state.action.openSettings"));
    manage.addEventListener("click", recovery.openSettings);
    slot.replaceChildren(errorBox(rawTestid, refusal, {
      rootClass: "media-capability-unavailable",
      rootRole: "status",
      messageKey: "media.capability.absent",
      actionSlot: manage,
    }));
    return;
  }
  showMediaFailureOrRefusalLayered(err, slot, rawTestid, idSuffix, recovery,
    {});
}

export function renderHomeView(ctx: MediaViewContext): HomeViewHandle {
  const { winId, content, navigate } = ctx;

  const loading = skeleton(`media-home-loading-${winId}`, { labelKey: "media.list.loading" });
  const errorBoxSlot = el("div", {
    class: "media-error-slot",
    "data-testid": `media-home-error-${winId}`,
    hidden: "true",
  });
  const body = el("div", { class: "media-home", "data-testid": `media-home-${winId}` });

  const resumeHead = el("h2", {
    class: "media-row-head",
    "data-i18n": "media.home.resume",
    hidden: "true",
  }, t("media.home.resume"));
  const resumeGrid = createItemGrid(winId, "media-home-resume", (item) => {
    navigate({ kind: "item", itemId: item.id });
  }, { layout: "row" });
  resumeGrid.root.hidden = true;

  // NextUp 行(naslo-6xx.35):独立读腿 + 行内错误盒(拒绝逐字呈现,
  // 不拖垮聚合行;空行保持隐藏)。
  const nextUpHead = el("h2", {
    class: "media-row-head",
    "data-testid": `media-home-nextup-head-${winId}`,
    "data-i18n": "media.home.nextUp",
    hidden: "true",
  }, t("media.home.nextUp"));
  const nextUpErrorSlot = el("div", {
    class: "media-error-slot",
    "data-testid": `media-home-nextup-error-${winId}`,
    hidden: "true",
  });
  const nextUpGrid = createItemGrid(winId, "media-home-nextup", (item) => {
    navigate({ kind: "item", itemId: item.id });
  }, { layout: "row" });
  nextUpGrid.root.hidden = true;

  const latestHead = el("h2", {
    class: "media-row-head",
    "data-i18n": "media.home.latest",
    hidden: "true",
  }, t("media.home.latest"));
  const latestGrid = createItemGrid(winId, "media-home-latest", (item) => {
    navigate({ kind: "item", itemId: item.id });
  }, { layout: "row" });
  latestGrid.root.hidden = true;

  const libsBox = el("div", { class: "media-home-libraries", "data-testid": `media-home-libraries-${winId}` });

  body.append(
    resumeHead, resumeGrid.root,
    nextUpHead, nextUpErrorSlot, nextUpGrid.root,
    latestHead, latestGrid.root,
    libsBox,
  );
  content.append(loading, errorBoxSlot, body);

  let seq = 0;
  let abort: AbortController | null = null;
  let nextUpSeq = 0;
  let nextUpAbort: AbortController | null = null;
  let homeFailure: { code: string; message: string } | null = null;
  let nextUpFailure: { code: string; message: string } | null = null;

  function syncNextUpFailure(): void {
    const sharesRequiredFailure = homeFailure !== null
      && nextUpFailure !== null
      && homeFailure.code === nextUpFailure.code
      && homeFailure.message === nextUpFailure.message;
    nextUpErrorSlot.hidden = nextUpFailure === null || sharesRequiredFailure;
  }

  function renderLibrarySections(libs: MediaLibrary[]): void {
    libsBox.replaceChildren();
    const byType = new Map<string, MediaLibrary[]>();
    for (const lib of libs) {
      const list = byType.get(lib.collectionType) ?? [];
      list.push(lib);
      byType.set(lib.collectionType, list);
    }
    const types = [
      ...SECTION_ORDER.filter((s) => byType.has(s)),
      ...[...byType.keys()].filter((s) => !(SECTION_ORDER as readonly string[]).includes(s)).sort(),
    ];
    for (const type of types) {
      const head = el("h2", { class: "media-row-head" }, sectionTitle(type));
      const section = el("div", {
        class: "media-library-section",
        "data-testid": `media-home-section-${winId}-${type}`,
      });
      for (const lib of byType.get(type) ?? []) {
        const card = el("button", {
          type: "button",
          class: "media-card media-card-library",
          "data-testid": `media-library-card-${winId}-${lib.libraryUid}`,
        });
        card.append(
          el("span", { class: "media-card-poster", "aria-hidden": "true" },
            functionalIcon("library", { size: 24 })),
          el("span", { class: "media-card-name" }, lib.name),
          el("span", { class: "media-card-meta" }, lib.collectionType),
        );
        card.addEventListener("click", () => {
          navigate({ kind: "library", libraryUid: lib.libraryUid, name: lib.name, collectionType: lib.collectionType });
        });
        section.append(card);
      }
      libsBox.append(head, section);
    }
    if (libs.length === 0) {
      // Empty face (not a bare line): the library glyph, the catalog's
      // honest "none yet" word, and the REAL in-app entry — the Libraries
      // admin surface (nav's own destination; no invented copy or link).
      const empty = el("div", {
        class: "media-empty",
        "data-testid": `media-home-nolibraries-${winId}`,
      });
      // naslo-qom4: the management CTA is role-pruned with the nav item
      // (fail-closed); a non-admin keeps the honest "none yet" copy only.
      const openBtn = ctx.adminVisible
        ? el("button", {
            type: "button",
            class: "media-btn media-empty-action",
            "data-testid": `media-home-nolibraries-open-${winId}`,
            "data-i18n": "media.nav.admin",
          }, t("media.nav.admin"))
        : undefined;
      openBtn?.addEventListener("click", () => navigate({ kind: "admin" }));
      empty.append(
        el("span", { class: "media-empty-art", "aria-hidden": "true" },
          functionalIcon("library", { size: 40 })),
        el("p", {
          class: "media-empty-title",
          "data-i18n": "media.home.libraries.empty",
        }, t("media.home.libraries.empty")),
      );
      if (openBtn !== undefined) empty.append(openBtn);
      libsBox.append(empty);
    }
  }

  /** The NextUp leg: independent of the aggregate (a refusal here renders
   * in its own box with retry; the required reads never wait on it). */
  async function loadNextUp(): Promise<void> {
    const mySeq = ++nextUpSeq;
    nextUpAbort?.abort();
    const ac = new AbortController();
    nextUpAbort = ac;
    nextUpErrorSlot.hidden = true;
    try {
      const page = await fetchMediaNextUp({}, { signal: ac.signal });
      if (mySeq !== nextUpSeq) return;
      nextUpFailure = null;
      nextUpGrid.setItems(page.items);
      const has = page.items.length > 0;
      nextUpHead.hidden = !has;
      nextUpGrid.root.hidden = !has;
      syncNextUpFailure();
    } catch (err: unknown) {
      if (mySeq !== nextUpSeq) return;
      nextUpFailure = refuseOf(err);
      nextUpHead.hidden = true;
      nextUpGrid.root.hidden = true;
      // Nine-state word present → actionable reason + recovery in place;
      // otherwise the layered verbatim face. Never folded into "no row".
      showHomeFailure(err, nextUpErrorSlot, `media-home-nextup-refusal-${winId}`, `nextup-${winId}`, {
        retry: () => void loadNextUp(),
        ...(ctx.adminVisible
          ? { openLibraries: () => navigate({ kind: "admin" }) as void, openSettings: openAdminSurface }
          : {}),
      });
      syncNextUpFailure();
    }
  }

  async function load(): Promise<void> {
    const mySeq = ++seq;
    abort?.abort();
    const ac = new AbortController();
    abort = ac;
    loading.hidden = false;
    errorBoxSlot.hidden = true;
    try {
      const [home, libs] = await Promise.all([
        fetchMediaHome({ signal: ac.signal }),
        fetchMediaLibraries({ signal: ac.signal }),
      ]);
      if (mySeq !== seq) return;
      resumeGrid.setItems(home.resume);
      resumeHead.hidden = home.resume.length === 0;
      resumeGrid.root.hidden = home.resume.length === 0;
      latestGrid.setItems(home.latest);
      latestHead.hidden = home.latest.length === 0;
      latestGrid.root.hidden = home.latest.length === 0;
      renderLibrarySections(libs);
      homeFailure = null;
      loading.hidden = true;
      syncNextUpFailure();
    } catch (err: unknown) {
      if (mySeq !== seq) return;
      homeFailure = refuseOf(err);
      // Nine-state word present → actionable reason + recovery entry in
      // place (naslo-6xx.10); otherwise the layered verbatim face with its
      // own retry. In place only — no toast on the read path.
      showHomeFailure(err, errorBoxSlot, `media-home-refusal-${winId}`, `home-${winId}`, {
        retry: () => { void load(); void loadNextUp(); },
        ...(ctx.adminVisible
          ? { openLibraries: () => navigate({ kind: "admin" }) as void, openSettings: openAdminSurface }
          : {}),
      });
      errorBoxSlot.hidden = false;
      loading.hidden = true;
      syncNextUpFailure();
    }
  }

  const unsubLocale = languageStore.subscribe(() => {
    // Section titles re-resolve; a full reload is the honest refresh.
    void load();
    void loadNextUp();
  });

  void load();
  void loadNextUp();

  return {
    teardown: () => {
      seq += 1;
      abort?.abort();
      nextUpSeq += 1;
      nextUpAbort?.abort();
      unsubLocale();
    },
  };
}
