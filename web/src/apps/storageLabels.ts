import { t, type CatalogKey } from "../i18n.ts";

/** Localize the storage API's frozen status words at the presentation edge.
 * Values outside the known vocabulary stay verbatim so a newer server word
 * is never hidden or guessed. The API payload itself remains unchanged. */
const MANAGEMENT_LABELS: Record<string, CatalogKey> = {
  Managed: "storage.status.management.managed",
  External: "storage.status.management.external",
};

const AVAILABILITY_LABELS: Record<string, CatalogKey> = {
  Available: "storage.status.availability.available",
  Unavailable: "storage.status.availability.unavailable",
  Unknown: "storage.status.availability.unknown",
};

export function storageManagementLabel(value: string): string {
  const key = MANAGEMENT_LABELS[value];
  return key === undefined ? value : t(key);
}

export function storageAvailabilityLabel(value: string): string {
  const key = AVAILABILITY_LABELS[value];
  return key === undefined ? value : t(key);
}
