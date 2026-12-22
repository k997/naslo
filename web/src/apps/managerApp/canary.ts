/*
 * Manager-module canary (naslo-rpjx Phase 3): the string literal that
 * MUST be present in the manager lazy chunk and MUST be absent from
 * every file statically reachable from the core entry (single-build
 * discipline). The assignment to a window property is the
 * minifier-surviving carrier (a bare exported constant can be renamed or
 * dropped; a property write on the global object cannot be proved
 * side-effect-free, so it stays in the chunk).
 *
 * Verification consumers:
 *   - web/scripts/verify-manager-lazy.mjs (npm run verify:manager-lazy):
 *     scans the single dist for this literal over the static-reachability
 *     graph of index.html's entry;
 *   - internal/web/embed_test.go TestDistManagerCodeIsLazyOnly: the same
 *     assertion over the committed Go embed FS.
 */
export const NASLO_MANAGER_MODULE_CANARY = "naslo-manager-module";

if (typeof window !== "undefined") {
  (window as { __NASLO_MANAGER_MODULE__?: string }).__NASLO_MANAGER_MODULE__ =
    NASLO_MANAGER_MODULE_CANARY;
}
