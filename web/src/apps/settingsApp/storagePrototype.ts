/*
 * Dev-only visual prototype for Settings → Spaces & Disks (naslo-ywch).
 *
 * Converged from the three naslo-e9rd variants (atlas / ledger / map) into
 * ONE discussable direction: the "Space Atlas" recomposition — spaces as a
 * scannable card directory first, topology and disks as supporting
 * subsections, and a detail record with hairline label/value rows.
 *
 * The helper only recomposes this view's LIVE nodes after render (no
 * clones), so real API data, event handlers and behavior stay intact.
 * Production keeps its own layout; the prototype loads in dev builds only
 * and can be switched off from the floating pill (or ?prototype=0).
 */
import { el } from "../../ui/dom.ts";

function enabledFromUrl(): boolean {
  return new URL(window.location.href).searchParams.get("prototype") !== "0";
}

function writeEnabledToUrl(enabled: boolean): void {
  const url = new URL(window.location.href);
  if (enabled) url.searchParams.delete("prototype");
  else url.searchParams.set("prototype", "0");
  window.history.replaceState(window.history.state, "", url);
}

/** Register the mounted storage view; returns whether the prototype starts
 * enabled (the URL keeps the toggle across re-renders). */
export function registerStoragePrototype(): boolean {
  const enabled = enabledFromUrl();
  writeEnabledToUrl(enabled);
  return enabled;
}

/** Dev pill: marks the prototype and offers the production layout toggle. */
function switcher(
  enabled: boolean,
  onChange: (enabled: boolean) => void,
): HTMLElement {
  const bar = el("nav", {
    class: "storage-prototype-switcher",
    "aria-label": "临时原型：Spaces & Disks 视觉方案",
    "data-testid": "storage-prototype-switcher",
    "data-prototype": enabled ? "on" : "off",
  });
  bar.append(el("span", { class: "storage-prototype-flag" }, "临时原型"));

  const toggle = el("button", {
    type: "button",
    class: "storage-prototype-toggle",
    "data-testid": "storage-prototype-toggle",
  }, enabled ? "查看原版" : "返回方案");
  toggle.addEventListener("click", () => {
    const next = !enabled;
    writeEnabledToUrl(next);
    onChange(next);
  });
  bar.append(toggle);
  return bar;
}

function surface(className: string, ...nodes: (Element | null)[]): HTMLElement {
  const wrapper = el("section", { class: className });
  for (const node of nodes) if (node !== null) wrapper.append(node);
  return wrapper;
}

function isSpacesHeader(node: Element): boolean {
  return node.matches(".naslo-pagehead") &&
    node.querySelector('[data-i18n="storage.spaces.title"]') !== null;
}

function isDiskSection(node: Element): boolean {
  return node.querySelector('[data-testid="storage-disks-reload"]') !== null;
}

function isTestId(node: Element, value: string): boolean {
  return node.getAttribute("data-testid") === value;
}

/** Recompose the live detail nodes too, so the direction stays reviewable
 * after opening a space. Existing forms and buttons stay on their original
 * elements and retain their handlers. Record first, then status panels,
 * then resources; every other section (migrate, danger zone, …) keeps its
 * production order after the recomposed content. */
function applyStorageDetailLayout(
  root: HTMLElement,
  direct: Element[],
  onChange: (enabled: boolean) => void,
): boolean {
  const title = direct.find((node) => isTestId(node, "storage-space-name")) ?? null;
  if (title === null) return false;

  const fields = direct.filter((node) => node.classList.contains("settings-field"));
  const binding = direct.find((node) => isTestId(node, "storage-binding")) ?? null;
  const grants = direct.find((node) => isTestId(node, "storage-grants")) ?? null;
  const relations = direct.find((node) => isTestId(node, "storage-detail-relations-warning")) ?? null;
  const drift = direct.find((node) => isTestId(node, "storage-drift-panel")) ?? null;
  const back = direct.find((node) => isTestId(node, "storage-detail-back")) ?? null;
  const notices = direct.filter((node) => isTestId(node, "storage-drift-error"));
  const used = new Set([title, ...fields, binding, grants, relations, drift, back, ...notices]);
  const leftovers = direct.filter((node) => !used.has(node));

  const record = surface("storage-prototype-detail-record", title, ...fields);
  const alerts = surface("storage-prototype-detail-alerts", relations, drift);
  const resources = el("div", { class: "storage-prototype-detail-resources" });
  if (binding !== null) resources.append(binding);
  if (grants !== null) resources.append(grants);
  const content = el("div", { class: "storage-prototype-detail" });
  content.append(...notices, record, alerts, resources);

  root.replaceChildren(content, ...leftovers);
  if (back !== null) root.append(back);
  root.append(switcher(enabledFromUrl(), onChange));
  return true;
}

/** Reorders and wraps the live nodes; nothing is cloned, so row actions
 * survive. Layout order: spaces directory first, then the supporting
 * subsections (create panel, topology, disks, init). */
export function applyStoragePrototypeLayout(
  root: HTMLElement,
  enabled: boolean,
  onChange: (enabled: boolean) => void,
): void {
  root.dataset["storagePrototype"] = enabled ? "on" : "off";

  const direct = Array.from(root.children);
  if (enabled && applyStorageDetailLayout(root, direct, onChange)) return;
  if (!enabled) {
    root.append(switcher(enabled, onChange));
    return;
  }

  const spacesHeader = direct.find(isSpacesHeader) ?? null;
  const spacesTable = direct.find((node) => node.matches('[data-testid="storage-spaces-list"]')) ?? null;
  const spacesEmpty = direct.find((node) => node.matches('[data-testid="storage-spaces-empty"]')) ?? null;
  const spacesError = direct.find((node) => node.matches('[data-testid="storage-spaces-error"]')) ?? null;
  const createPanel = direct.find((node) => node.matches('[data-testid="storage-spaces-create-panel"]')) ?? null;
  const topology = direct.find((node) => node.matches('[data-testid="storage-topology"]')) ?? null;
  const disks = direct.find(isDiskSection) ?? null;
  const init = direct.find((node) => node.matches('[data-testid="storage-init"]')) ?? null;

  if (spacesHeader === null && spacesTable === null) {
    root.replaceChildren(...direct, switcher(enabled, onChange));
    return;
  }

  const used = new Set([spacesHeader, spacesTable, spacesEmpty, spacesError, createPanel, topology, disks, init]);
  const leftovers = direct.filter((node) => !used.has(node));

  const directory = surface("storage-prototype-directory", spacesError, spacesTable, spacesEmpty);
  const content = el("div", { class: "storage-prototype-list" });
  content.append(directory);
  if (createPanel !== null) content.append(createPanel);
  if (topology !== null) content.append(topology);
  if (disks !== null) content.append(disks);
  if (init !== null) content.append(init);

  root.replaceChildren();
  if (spacesHeader !== null) root.append(spacesHeader);
  root.append(content, ...leftovers, switcher(enabled, onChange));
}
