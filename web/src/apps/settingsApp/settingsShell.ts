/*
 * Settings shell (统一设置宿主, naslo-occ4i; chrome from the naslo-rpjx
 * Phase 3 split): the two-pane category-navigation chrome (§11.1 管理页:
 * 分类/列表/详情/表单) of the ONE Settings host. The shell owns only
 * chrome: sidebar groups, the mobile three-level nav, the active panel,
 * focus restore on tab switch, a locale re-render subscription, and the
 * contribution re-render (management tabs join at runtime when the
 * manager chunk registers them — settingsContributions.ts). Tab
 * membership, role trimming, tab bodies and the window-lifetime watch
 * stay with the host (settingsApp.ts).
 *
 * DOM shape, data-testids (`settings-tab-<id>`, `settings-mobile-*`,
 * `settings-panel*`) and CSS classes are unchanged so the e2e/unit
 * vocabulary carries over from both former hosts unchanged.
 */
import { t, languageStore, type CatalogKey } from "../../i18n.ts";
import { el } from "../../ui/dom.ts";
import { functionalIcon, type FunctionalIconName } from "../../ui/icons/index.ts";
import { subscribeSettingsContributions } from "./settingsContributions.ts";
import "../../styles/settings.css";

/** One navigable tab (id + catalog key + nav icon). */
export interface SettingsShellTab {
  readonly id: string;
  readonly titleKey: CatalogKey;
  readonly icon: FunctionalIconName;
}

/** One navigation group (caption + its tabs). A caption only separates
 * MULTI-entry groups (naslo-l0be acceptance: a lone entry under its own
 * caption reads as a duplicated row). */
export interface SettingsShellGroup {
  readonly labelKey: CatalogKey;
  readonly tabs: readonly SettingsShellTab[];
}

export interface SettingsShellOptions {
  /** The owning window id (teardown watch + testid suffix). */
  readonly windowId: string;
  /** Root data-testid: `app-settings-<winId>`. */
  readonly rootTestId: string;
  /** App title key (nav aria-label vocabulary). */
  readonly appTitleKey: CatalogKey;
  /** Deep-link start tab (the window's resourceKey). Honored only when it
   * names a tab in the VISIBLE set at first render; anything else — empty,
   * unknown id, a not-yet-contributed management tab — falls back to the
   * first visible tab (honest fallback, never a dead panel). */
  readonly initialTab?: string;
  /** Re-read on every render: the groups THIS principal may see
   * (authorization decides visibility, naslo-8rqx — the host owns the
   * trimming evidence). */
  readonly visibleGroups: () => ReadonlyArray<SettingsShellGroup>;
  /** The host's default tab. It wins whenever it names a tab in the
   * VISIBLE set (naslo-9o28c: the role-aware default — an ADMIN opens
   * the system overview); anything else falls through to the first
   * visible tab, and an empty visible set falls back to this answer. */
  readonly fallbackTab: (groups: ReadonlyArray<SettingsShellGroup>) => string;
  /** Renders one tab's body into the panel content root. Views own and
   * refresh their own content from here. */
  readonly renderTab: (tabId: string, panelContent: HTMLElement) => void;
  /** Window-lifetime watch: the host registers a callback that fires when
   * the owning window leaves the window manager (core host: wm store;
   * manager host: the shared windowManager singleton). */
  readonly watchWindow: (cb: () => void) => () => void;
  /** Host cleanup (selector stores, notices) invoked once, right after
   * the shell's own listeners detach, when the owning window is gone. */
  readonly onTeardown?: () => void;
}

/** The group icon for the mobile nav's group level (same mapping the
 * core host used; presentation-only captions). */
function groupIcon(labelKey: CatalogKey): FunctionalIconName {
  switch (labelKey) {
    case "settings.group.general": return "settings-2";
    case "settings.group.storage": return "hard-drive";
    case "settings.group.network": return "network";
    case "settings.group.accounts": return "users";
    default: return "server";
  }
}

function navIcon(name: FunctionalIconName): HTMLElement {
  const icon = el("span", { class: "settings-nav-icon", "aria-hidden": "true" });
  icon.append(functionalIcon(name, { size: 17 }));
  return icon;
}

function keyOf(groups: ReadonlyArray<SettingsShellGroup>, tabId: string): CatalogKey {
  for (const group of groups) {
    for (const tab of group.tabs) {
      if (tab.id === tabId) return tab.titleKey;
    }
  }
  // Unreachable for an active tab (render only iterates visible groups);
  // the app title key is a typed, honest last resort — never a guess that
  // could render blank chrome.
  return "app.settings.title";
}

function iconOf(groups: ReadonlyArray<SettingsShellGroup>, tabId: string): FunctionalIconName {
  for (const group of groups) {
    for (const tab of group.tabs) {
      if (tab.id === tabId) return tab.icon;
    }
  }
  return "settings-2";
}

/** Renders the shared settings chrome. The returned root is the window
 * body; the shell tears itself down when the owning window closes
 * (watchWindow) or the host removes the root. */
export function renderSettingsShell(opts: SettingsShellOptions): HTMLElement {
  const groups = (): ReadonlyArray<SettingsShellGroup> => opts.visibleGroups();
  const fallback = (): string => {
    // The host's default (role-aware, naslo-9o28c) decides the landing
    // tab when it is visible; the first visible tab stays the honest
    // fallback for any other answer (empty visible set included).
    const preferred = opts.fallbackTab(groups());
    if (groups().some((g) => g.tabs.some((tab) => tab.id === preferred))) return preferred;
    return groups()[0]?.tabs[0]?.id ?? preferred;
  };
  const honorsInitial = (): string | null => {
    const wanted = opts.initialTab;
    if (wanted === undefined || wanted === "") return null;
    return groups().some((g) => g.tabs.some((tab) => tab.id === wanted)) ? wanted : null;
  };
  let active = honorsInitial() ?? fallback();
  let mobileNavLevel: "groups" | "categories" | "panel" = "panel";
  let mobileGroupIndex = groups().findIndex((group) => group.tabs.some((tab) => tab.id === active));

  const box = el("div", { class: "settings-root", "data-testid": opts.rootTestId });

  function render(focusTestId?: string): void {
    const visible = groups();
    const workspace = el("div", { class: "settings-layout" });
    const sidebar = el("aside", {
      class: "settings-sidebar",
      "aria-label": t(opts.appTitleKey),
    });
    const tabs = el("div", { class: "settings-tabs", role: "tablist" });
    // Defensive trim (naslo-8rqx): if the visible set changed under an
    // open window such that `active` is no longer visible, fall back
    // instead of rendering an unreachable active tab.
    if (!visible.some((g) => g.tabs.some((tab) => tab.id === active))) {
      active = fallback();
      mobileGroupIndex = visible.findIndex((g) => g.tabs.some((tab) => tab.id === active));
    }
    for (const group of visible) {
      const groupBox = el("div", { class: "settings-navgroup", role: "presentation" });
      if (group.tabs.length > 1) {
        groupBox.append(el("div", {
          class: "settings-navgroup-label",
          role: "presentation",
          "data-i18n": group.labelKey,
        }, t(group.labelKey)));
      }
      for (const tab of group.tabs) {
        const btn = el(
          "button",
          {
            type: "button",
            class: `settings-tab${active === tab.id ? " is-active" : ""}`,
            role: "tab",
            "data-testid": `settings-tab-${tab.id}`,
            "aria-selected": active === tab.id ? "true" : "false",
          },
        );
        btn.append(navIcon(tab.icon), el("span", { "data-i18n": tab.titleKey }, t(tab.titleKey)));
        btn.addEventListener("click", () => {
          if (active === tab.id) return;
          active = tab.id;
          mobileGroupIndex = visible.findIndex((entry) => entry.tabs.some((x) => x.id === tab.id));
          mobileNavLevel = "panel";
          render(`settings-tab-${tab.id}`);
        });
        groupBox.append(btn);
      }
      tabs.append(groupBox);
    }
    sidebar.append(tabs);

    const mobileNav = el("nav", {
      class: "settings-mobile-nav",
      "data-testid": "settings-mobile-nav",
      "data-level": mobileNavLevel,
      "aria-label": t(opts.appTitleKey),
    });
    const mobileGroups = el("div", { class: "settings-mobile-groups" });
    for (let index = 0; index < visible.length; index += 1) {
      const group = visible[index];
      if (group === undefined) continue;
      const button = el("button", {
        type: "button",
        class: "settings-mobile-navitem",
        "data-testid": `settings-mobile-group-${index}`,
        "aria-current": mobileGroupIndex === index ? "true" : "false",
      });
      button.append(
        navIcon(groupIcon(group.labelKey)),
        el("span", { "data-i18n": group.labelKey }, t(group.labelKey)),
        el("span", { class: "settings-mobile-navcount" }, String(group.tabs.length)),
      );
      button.addEventListener("click", () => {
        mobileGroupIndex = index;
        active = group.tabs[0]?.id ?? active;
        mobileNavLevel = "categories";
        render(`settings-mobile-tab-${active}`);
      });
      mobileGroups.append(button);
    }
    mobileNav.append(mobileGroups);

    const group = visible[mobileGroupIndex] ?? visible[0]!;
    const mobileCategories = el("div", { class: "settings-mobile-categories" });
    const groupBack = el("button", {
      type: "button",
      class: "settings-mobile-back",
      "data-testid": "settings-mobile-back-groups",
      "data-i18n": "settings.mobile.allGroups",
    }, t("settings.mobile.allGroups"));
    groupBack.addEventListener("click", () => {
      mobileNavLevel = "groups";
      render(`settings-mobile-group-${mobileGroupIndex}`);
    });
    mobileCategories.append(groupBack, el("h2", {
      class: "settings-mobile-heading",
      "data-i18n": group.labelKey,
    }, t(group.labelKey)));
    for (const tab of group.tabs) {
      const button = el("button", {
        type: "button",
        class: "settings-mobile-navitem",
        "data-testid": `settings-mobile-tab-${tab.id}`,
        "aria-current": active === tab.id ? "page" : "false",
        "data-i18n": tab.titleKey,
      }, t(tab.titleKey));
      button.prepend(navIcon(tab.icon));
      button.append(el("span", { class: "settings-mobile-chevron", "aria-hidden": "true" }, "›"));
      button.addEventListener("click", () => {
        active = tab.id;
        mobileNavLevel = "panel";
        render("settings-mobile-back-categories");
      });
      mobileCategories.append(button);
    }
    mobileNav.append(mobileCategories);

    const panel = el("main", { class: "settings-panel", "data-testid": "settings-panel" });
    const panelContent = el("div", {
      class: "settings-panel-content",
      "data-testid": "settings-panel-content",
    });
    const mobileContext = el("div", { class: "settings-mobile-context" });
    const panelBack = el("button", {
      type: "button",
      class: "settings-mobile-back",
      "data-testid": "settings-mobile-back-categories",
      "data-i18n": "settings.mobile.back",
    }, t("settings.mobile.back"));
    panelBack.addEventListener("click", () => {
      mobileNavLevel = "categories";
      render(`settings-mobile-tab-${active}`);
    });
    const activeKey = keyOf(visible, active);
    mobileContext.append(
      panelBack,
      navIcon(iconOf(visible, active)),
      el("div", { class: "settings-mobile-context-title", "data-i18n": activeKey }, t(activeKey)),
    );
    opts.renderTab(active, panelContent);
    // Views own and refresh their content root. Keep the mobile
    // breadcrumb as a sibling so asynchronous re-renders cannot erase it.
    panel.append(mobileContext, panelContent);
    mobileNav.dataset["level"] = mobileNavLevel;
    workspace.dataset["mobileLevel"] = mobileNavLevel;
    workspace.dataset["activeTab"] = active;
    workspace.append(sidebar, mobileNav, panel);
    box.replaceChildren(workspace);
    if (focusTestId !== undefined) {
      box.querySelector<HTMLElement>(`[data-testid="${focusTestId}"]`)?.focus();
    }
  }

  const unsubLocale = languageStore.subscribe(() => render());
  // Management tabs join at runtime (manager chunk registration): the
  // nav re-renders once per register call. The active tab survives — the
  // render's defensive trim falls back only when it left the visible set.
  const unsubContribs = subscribeSettingsContributions(() => render());
  const unsubWm = opts.watchWindow(() => teardown());
  let torn = false;
  function teardown(): void {
    if (torn) return;
    torn = true;
    unsubLocale();
    unsubContribs();
    unsubWm();
    opts.onTeardown?.();
  }

  render();
  return box;
}
