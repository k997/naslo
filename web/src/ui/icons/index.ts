/*
 * Icon system entry (naslo-tksl): application icons (designed squircle
 * artwork) and functional icons (Lucide) are separate sets per
 * docs/design/web-ui-spec.md §4. Callers import from here, never from
 * the sibling modules directly, so the split stays enforceable.
 */

export {
  DESIGNED_APP_IDS,
  type DesignedAppId,
  type AppDesign,
  type IconPack,
  appIcon,
  registerIconPack,
  setActiveIconPack,
  activeIconPackId,
  resetIconPacksForTests,
} from "./appIcons.ts";
export {
  FUNCTIONAL_ICON_NAMES,
  type FunctionalIconName,
  functionalIcon,
} from "./functionalIcons.ts";
