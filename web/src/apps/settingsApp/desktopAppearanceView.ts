/* Desktop wallpaper controls (naslo-pc8q, web-ui-spec §2). */
import "../../styles/wallpaper.css";
import { t } from "../../i18n.ts";
import { el } from "../../ui/dom.ts";
import {
  OFFICIAL_WALLPAPERS,
  WallpaperError,
  loadWallpaper,
  selectOfficialWallpaper,
  setCustomWallpaper,
  wallpaperStore,
  type WallpaperErrorCode,
} from "../../wallpaper.ts";

const ERROR_KEYS: Record<WallpaperErrorCode, "wallpaper.error.unsupported" | "wallpaper.error.tooLarge" | "wallpaper.error.storage"> = {
  "unsupported-image": "wallpaper.error.unsupported",
  "image-too-large": "wallpaper.error.tooLarge",
  "storage-unavailable": "wallpaper.error.storage",
};

export function renderDesktopAppearanceView(root: HTMLElement, preferences?: HTMLElement): void {
  let busy = false;
  let errorKey: (typeof ERROR_KEYS)[WallpaperErrorCode] | "wallpaper.error.loadMissing" | "wallpaper.error.loadUnavailable" | null = null;

  function render(): void {
    const state = wallpaperStore.getState();
    const section = el("section", { class: "wallpaper-settings", "data-testid": "wallpaper-settings" });
    section.append(
      el("h3", { class: "wallpaper-settings-title", "data-i18n": "wallpaper.title" }, t("wallpaper.title")),
      el("p", { class: "wallpaper-settings-copy", "data-i18n": "wallpaper.description" }, t("wallpaper.description")),
    );

    const presets = el("div", { class: "wallpaper-presets", role: "group", "data-testid": "wallpaper-presets" });
    for (const wallpaper of OFFICIAL_WALLPAPERS) {
      const selected = state.selection.kind === "official" && state.selection.id === wallpaper.id;
      const button = el("button", {
        type: "button",
        class: `wallpaper-option${selected ? " is-selected" : ""}`,
        "data-testid": `wallpaper-preset-${wallpaper.id}`,
        "data-wallpaper-swatch": wallpaper.id,
        "aria-pressed": String(selected),
        ...(busy ? { disabled: "true" } : {}),
      });
      button.append(
        el("span", { class: "wallpaper-swatch", "aria-hidden": "true" }),
        el("span", { class: "wallpaper-option-label", "data-i18n": wallpaper.labelKey }, t(wallpaper.labelKey)),
      );
      button.addEventListener("click", () => {
        try {
          selectOfficialWallpaper(wallpaper.id);
          errorKey = null;
        } catch {
          errorKey = "wallpaper.error.storage";
        }
        render();
      });
      presets.append(button);
    }
    section.append(presets);

    const actions = el("div", { class: "wallpaper-actions" });
    const fileInput = el("input", {
      type: "file",
      accept: "image/png,image/jpeg,image/webp",
      hidden: "true",
      "data-testid": "wallpaper-file-input",
      "aria-label": t("wallpaper.upload"),
    });
    fileInput.addEventListener("change", () => {
      const file = fileInput.files?.[0];
      if (file === undefined) return;
      busy = true;
      errorKey = null;
      render();
      void setCustomWallpaper(file).then(() => {
        errorKey = null;
      }).catch((error: unknown) => {
        errorKey = error instanceof WallpaperError ? ERROR_KEYS[error.code] : "wallpaper.error.storage";
      }).finally(() => {
        busy = false;
        render();
      });
    });
    const upload = el("button", {
      type: "button",
      class: "settings-action settings-action-primary",
      "data-testid": "wallpaper-upload",
      "data-i18n": busy ? "wallpaper.uploading" : "wallpaper.upload",
      "aria-busy": String(busy),
      ...(busy ? { disabled: "true" } : {}),
    }, t(busy ? "wallpaper.uploading" : "wallpaper.upload"));
    upload.addEventListener("click", () => fileInput.click());
    actions.append(upload, fileInput);

    if (state.selection.kind === "custom") {
      const reset = el("button", {
        type: "button",
        class: "settings-action",
        "data-testid": "wallpaper-reset",
        "data-i18n": "wallpaper.reset",
        ...(busy ? { disabled: "true" } : {}),
      }, t("wallpaper.reset"));
      reset.addEventListener("click", () => {
        try {
          selectOfficialWallpaper("aurora");
          errorKey = null;
        } catch {
          errorKey = "wallpaper.error.storage";
        }
        render();
      });
      actions.append(reset);
    }
    section.append(actions);

    const officialId = state.selection.kind === "official" ? state.selection.id : null;
    const statusKey = officialId === null
      ? "wallpaper.selected.custom"
      : OFFICIAL_WALLPAPERS.find((item) => item.id === officialId)?.labelKey ?? "wallpaper.option.aurora";
    section.append(el("p", {
      class: "wallpaper-current",
      role: "status",
      "data-testid": "wallpaper-current",
      "data-i18n": statusKey,
    }, t(statusKey)));

    const resolvedError = errorKey ?? (state.loadError === "missing"
      ? "wallpaper.error.loadMissing"
      : state.loadError === "unavailable" ? "wallpaper.error.loadUnavailable" : null);
    if (resolvedError !== null) {
      section.append(el("p", {
        class: "wallpaper-error",
        role: "alert",
        "data-testid": "wallpaper-error",
        "data-i18n": resolvedError,
      }, t(resolvedError)));
    }
    // naslo-9o28c: personal preferences (language/theme/shortcuts) read
    // first; the wallpaper picker follows them — the frequent choices
    // lead, the occasional one closes the tab.
    root.replaceChildren(...(preferences === undefined ? [section] : [preferences, section]));
  }

  render();
  void loadWallpaper().then(render);
}
