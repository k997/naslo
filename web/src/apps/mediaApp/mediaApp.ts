/*
 * Media App (issue naslo-6xx.6.1, jellyfin.md §5.10): the影音 product
 * surface over the /api/media plane (api/media.ts, pinned to
 * internal/api/media.go — the contract's single source).
 *
 * Window contract: the app is a SINGLETON window (one Media surface per
 * session; registry policy). The body is a small view state machine:
 *
 *   home | library | folder | item | search | player | admin
 *
 * Navigation owns a back stack (item detail ↔ browser ↔ player); every
 * view renders into the shared content box and returns a teardown that
 * stops its own requests/reports (the player's stop report rides it —
 * playback state is reported even when the window dies, §5.9).
 *
 * UIP discipline: server refusals render through the shared errorBox;
 * media keeps its own nine-state reasons and recovery routes, and read
 * failures stay in place without duplicate toasts. Names/years/types are
 * product data — verbatim, never catalog copy.
 *
 * GPL discipline: every pixel is built from the design-system tokens
 * (styles/media.css consumes --naslo-* only); no jellyfin-web code, CSS,
 * or assets — the upstream is consulted for API behavior facts only
 * (jellyfin.md §5.6–§5.9, already folded into api/media.ts).
 */
import "../../styles/media.css";
import { t, languageStore } from "../../i18n.ts";
import { windowManager } from "../../wm/windowManager.ts";
import type { WindowRecord } from "../../wm/types.ts";
import { el } from "../../ui/dom.ts";
import { functionalIcon, type FunctionalIconName } from "../../ui/icons/functionalIcons.ts";
import { renderHomeView, type HomeViewHandle } from "./homeView.ts";
import { renderBrowserView, type BrowserViewHandle } from "./browserView.ts";
import { renderItemDetailView, type ItemDetailHandle } from "./itemDetailView.ts";
import { renderSearchView, type SearchViewHandle } from "./searchView.ts";
import { renderPlayerView, type PlayerViewHandle } from "./playerView.ts";
import { renderAdminView, type AdminViewHandle } from "./adminView.ts";
import { renderPlaylistsView, type PlaylistsViewHandle } from "./playlistsView.ts";
import { renderPlaylistDetailView, type PlaylistDetailHandle } from "./playlistDetailView.ts";
import { renderCollectionsView, type CollectionsViewHandle } from "./collectionsView.ts";
import { renderCollectionDetailView, type CollectionDetailHandle } from "./collectionDetailView.ts";
import { sessionStore } from "../../store/session.ts";

/** One location in the in-window navigation state machine. */
export type MediaView =
  | { kind: "home" }
  | { kind: "library"; libraryUid: string; name: string; collectionType: string }
  | { kind: "folder"; parentId: string; name: string }
  | { kind: "item"; itemId: string }
  | { kind: "playlists" }
  | { kind: "playlist"; playlistId: string; name: string }
  | { kind: "collections" }
  | { kind: "collection"; collectionId: string; name: string }
  | { kind: "search" }
  | {
      kind: "player";
      itemId: string;
      startTicks: number;
      /** Playback selection (naslo-w2uw; all optional): the version picked
       * on the detail face and any track picks that must ride the next
       * prepare. Absent fields = the historical default behavior. */
      mediaSourceId?: string;
      audioStreamIndex?: number;
      subtitleStreamIndex?: number;
    }
  | { kind: "admin" };

/** What every view gets from the shell. Views call navigate()/back() and
 * MUST stop their own timers/requests in their teardown. */
export interface MediaViewContext {
  winId: string;
  content: HTMLElement;
  navigate: (view: MediaView) => void;
  back: () => void;
  /** naslo-qom4: the admin surface visibility FACT (server-projected role,
   * fail-closed — anything but "ADMIN" hides the management entries; the
   * backend admin gates stay the authority, this is the visibility leg of
   * §11.1 授权先决定可见集合). */
  adminVisible: boolean;
}

interface ActiveView {
  teardown: () => void;
}

/** One back-stack entry. The scroll offset rides the entry (naslo-6xx.39):
 * captured when a browse view (library/folder) is left, re-applied after
 * back() remounts it — closure state per window, never a route cache. */
interface StackEntry {
  view: MediaView;
  scrollTop: number;
}

const NAV_ITEMS: ReadonlyArray<{
  view: MediaView;
  key: Parameters<typeof t>[0];
  testid: string;
  icon: FunctionalIconName;
}> = [
  { view: { kind: "home" }, key: "media.nav.home", testid: "home", icon: "home" },
  { view: { kind: "playlists" }, key: "media.nav.playlists", testid: "playlists", icon: "list-music" },
  { view: { kind: "collections" }, key: "media.nav.collections", testid: "collections", icon: "layers" },
  { view: { kind: "search" }, key: "media.nav.search", testid: "search", icon: "search" },
  { view: { kind: "admin" }, key: "media.nav.admin", testid: "admin", icon: "library" },
];

/** Renders one Media window body (registry AppComponent shape). */
export function renderMediaApp(record: WindowRecord): HTMLElement {
  const winId = record.id;

  /* --- navigation state ------------------------------------------------- */
  let current: MediaView = { kind: "home" };
  const stack: StackEntry[] = [];
  let active: ActiveView | null = null;
  let renderSeq = 0;

  /* --- static skeleton --------------------------------------------------- */
  const box = el("section", { class: "media-app", "data-testid": `app-media-${winId}` });

  const nav = el("nav", {
    class: "media-nav",
    "data-testid": `media-nav-${winId}`,
    "aria-label": t("app.media.title"),
  });
  // naslo-qom4: the admin nav item is management UI — role-pruned
  // fail-closed (settingsApp.visibleTabGroups 同款:server-projected role
  // 是唯一事实源,缺席/未知词形按非管理收口)。
  const adminVisible = sessionStore.getState().role === "ADMIN";
  const navButtons = new Map<string, HTMLButtonElement>();
  for (const item of adminVisible ? NAV_ITEMS : NAV_ITEMS.filter((i) => i.view.kind !== "admin")) {
    // Icon + label: the glyph decorates, the catalog label carries the
    // name (data-i18n sits on the leaf span so an applyI18n pass can
    // never wipe the icon).
    const btn = el("button", {
      type: "button",
      class: "media-nav-item",
      "data-testid": `media-nav-${item.testid}-${winId}`,
    }, functionalIcon(item.icon));
    btn.append(el("span", {
      class: "media-nav-label",
      "data-i18n": item.key,
    }, t(item.key)));
    btn.addEventListener("click", () => navigate(item.view));
    navButtons.set(item.testid, btn);
    nav.append(btn);
  }

  const backBtn = el("button", {
    type: "button",
    class: "media-nav-back",
    "data-testid": `media-nav-back-${winId}`,
    "aria-label": t("media.nav.back"),
    // Icon-only: the accessible name IS the catalog label (refreshed by
    // applyI18n's data-i18n-aria pass and the subscription below).
    "data-i18n-aria": "media.nav.back",
    hidden: "true",
  }, functionalIcon("chevron-left"));
  backBtn.addEventListener("click", () => back());
  nav.append(backBtn);

  const content = el("div", {
    class: "media-content",
    "data-testid": `media-content-${winId}`,
  });

  box.append(nav, content);

  /* --- navigation -------------------------------------------------------- */
  function isBrowseView(view: MediaView): boolean {
    return view.kind === "library" || view.kind === "folder";
  }

  function navigate(view: MediaView): void {
    // The offset must be read before render() clears the content box —
    // with the children gone the UA clamps the scroll to 0.
    const scrollTop = isBrowseView(current) ? content.scrollTop : 0;
    stack.push({ view: current, scrollTop });
    current = view;
    render();
  }

  function back(): void {
    const prev = stack.pop();
    if (prev === undefined) {
      current = { kind: "home" };
      render();
    } else {
      current = prev.view;
      // The listing is re-pulled on remount (freshness: detail-page edits
      // stay visible); its captured offset rides along for the restore.
      render(prev.scrollTop);
    }
  }

  /** Returns true when the view is the nav-highlighted fixed location. */
  function isNavActive(view: MediaView, current: MediaView): boolean {
    if (view.kind === "home") return current.kind === "home" || current.kind === "library" ||
      current.kind === "folder" || current.kind === "item" || current.kind === "player";
    if (view.kind === "playlists") return current.kind === "playlists" || current.kind === "playlist";
    if (view.kind === "collections") return current.kind === "collections" || current.kind === "collection";
    return current.kind === view.kind;
  }

  /* --- rendering ---------------------------------------------------------- */
  /** `restoreScrollTop` carries a browse view's captured offset on a
   * back() remount (naslo-6xx.39); forward navigation never restores. */
  function render(restoreScrollTop?: number): void {
    const seq = ++renderSeq;
    active?.teardown();
    active = null;
    content.replaceChildren();

    for (const [testid, btn] of navButtons) {
      const item = NAV_ITEMS.find((n) => n.testid === testid);
      btn.classList.toggle("media-nav-active", item !== undefined && isNavActive(item.view, current));
      btn.setAttribute("aria-current", item !== undefined && isNavActive(item.view, current) ? "page" : "false");
    }
    backBtn.hidden = stack.length === 0;

    const ctx: MediaViewContext = { winId, content, navigate, back, adminVisible };
    switch (current.kind) {
      case "home": {
        const h: HomeViewHandle = renderHomeView(ctx);
        active = { teardown: h.teardown };
        break;
      }
      case "library":
      case "folder": {
        const b: BrowserViewHandle = renderBrowserView(ctx, current, restoreScrollTop);
        active = { teardown: b.teardown };
        break;
      }
      case "item": {
        const d: ItemDetailHandle = renderItemDetailView(ctx, current.itemId);
        active = { teardown: d.teardown };
        break;
      }
      case "playlists": {
        const p: PlaylistsViewHandle = renderPlaylistsView(ctx);
        active = { teardown: p.teardown };
        break;
      }
      case "playlist": {
        const p: PlaylistDetailHandle = renderPlaylistDetailView(ctx, current.playlistId, current.name);
        active = { teardown: p.teardown };
        break;
      }
      case "collections": {
        const c: CollectionsViewHandle = renderCollectionsView(ctx);
        active = { teardown: c.teardown };
        break;
      }
      case "collection": {
        const c: CollectionDetailHandle = renderCollectionDetailView(ctx, current.collectionId, current.name);
        active = { teardown: c.teardown };
        break;
      }
      case "search": {
        const s: SearchViewHandle = renderSearchView(ctx);
        active = { teardown: s.teardown };
        break;
      }
      case "player": {
        const p: PlayerViewHandle = renderPlayerView(ctx, current.itemId, current.startTicks, {
          ...(current.mediaSourceId !== undefined ? { mediaSourceId: current.mediaSourceId } : {}),
          ...(current.audioStreamIndex !== undefined ? { audioStreamIndex: current.audioStreamIndex } : {}),
          ...(current.subtitleStreamIndex !== undefined
            ? { subtitleStreamIndex: current.subtitleStreamIndex }
            : {}),
        });
        active = { teardown: p.teardown };
        break;
      }
      case "admin": {
        const a: AdminViewHandle = renderAdminView(ctx);
        active = { teardown: a.teardown };
        break;
      }
    }
    void seq;
  }

  /* --- lifecycle ------------------------------------------------------------ */
  const unsubLocale = languageStore.subscribe(() => {
    // Nav copy re-renders with the catalog (the label leaf only — the
    // icon stays); the active view re-renders itself through its own
    // subscription (or a full re-render is safe: views are stateless
    // snapshots + their own fetches).
    for (const item of NAV_ITEMS) {
      const btn = navButtons.get(item.testid);
      if (btn === undefined) continue;
      const label = btn.querySelector<HTMLElement>(".media-nav-label");
      if (label === null) continue;
      label.setAttribute("data-i18n", item.key);
      label.textContent = t(item.key);
    }
    backBtn.setAttribute("aria-label", t("media.nav.back"));
  });
  const unsubWm = windowManager.subscribe(() => {
    // desktop.ts removes closed window DOM itself; this only drops the
    // component's own subscriptions and the active view (the player's
    // teardown sends its stop report — §5.9).
    if (!windowManager.getState().windows.some((w) => w.id === winId)) teardown();
  });
  let torn = false;
  function teardown(): void {
    if (torn) return;
    torn = true;
    active?.teardown();
    active = null;
    unsubLocale();
    unsubWm();
  }

  render();
  return box;
}
