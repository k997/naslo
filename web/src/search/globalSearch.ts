/*
 * Global search (issue naslo-53j.2, architecture.md §11.1): discovery and
 * opening ONLY — the index is apps (from the app registry) plus registered
 * resource names (folder/volume labels other modules add), matching is a
 * case-insensitive substring over labels, and a result carries just the
 * open target (appId + optional resourceKey). No action semantics: the
 * shell never renames, opens-with, or runs anything from here.
 *
 * Resource labels are user/product data (e.g. a share folder name), not UI
 * copy, so they are plain strings; app labels resolve through the i18n
 * catalog at query time (searchGlobal takes the locale).
 */
import { translate, type Locale } from "../i18n.ts";
import { listVisibleApps } from "../apps/registry.ts";
import { sessionStore } from "../store/session.ts";

export type SearchKind = "app" | "resource";

export interface ResourceRegistration {
  /** Stable identity for the resource (dedup key). */
  readonly id: string;
  /** Display name of the resource (product data, not catalog copy). */
  readonly label: string;
  /** The app that opens it. */
  readonly appId: string;
  /** The resource key passed to windowManager.open (per-resource binding). */
  readonly resourceKey: string;
}

export interface SearchResult {
  readonly id: string;
  readonly kind: SearchKind;
  /** Resolved, localized (apps) or verbatim (resources) display label. */
  readonly label: string;
  readonly appId: string;
  readonly resourceKey: string | null;
}

/** Cap on rendered results (the index itself is unbounded). */
export const MAX_RESULTS = 8;

const resources = new Map<string, ResourceRegistration>();

/** Registers one discoverable resource; returns the unregister function. */
export function registerResource(reg: ResourceRegistration): () => void {
  resources.set(reg.id, reg);
  return () => {
    if (resources.get(reg.id) === reg) resources.delete(reg.id);
  };
}

/** Test helper: drops all resource registrations (apps come from the
 * registry, which has its own resetApps). */
export function clearResources(): void {
  resources.clear();
}

/** Built-in index snapshot: apps from the registry (locale-resolved). */
export function builtInEntries(locale: Locale): SearchResult[] {
  return listVisibleApps(sessionStore.getState().role).map((app) => ({
    id: `app:${app.id}`,
    kind: "app" as const,
    label: translate(locale, app.titleKey),
    appId: app.id,
    resourceKey: null,
  }));
}

/** Query the index: apps first (registration order), then resources
 * (registration order), capped at MAX_RESULTS. An empty/whitespace query
 * returns nothing (the menu stays closed). */
export function searchGlobal(query: string, locale: Locale): SearchResult[] {
  const needle = query.trim().toLowerCase();
  if (needle === "") return [];
  const apps = builtInEntries(locale).filter((r) => r.label.toLowerCase().includes(needle));
  const hits: SearchResult[] = [];
  for (const reg of resources.values()) {
    hits.push({
      id: `resource:${reg.id}`,
      kind: "resource",
      label: reg.label,
      appId: reg.appId,
      resourceKey: reg.resourceKey,
    });
  }
  const resourceHits = hits.filter((r) => r.label.toLowerCase().includes(needle));
  return [...apps, ...resourceHits].slice(0, MAX_RESULTS);
}
