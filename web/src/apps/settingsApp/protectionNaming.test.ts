import { describe, expect, it } from "vitest";
import { translate } from "../../i18n.ts";

describe("Data Protection navigation and overview naming", () => {
  it.each([
    ["en", "Data Protection", "Version history", "Open file history"],
    ["zh", "数据保护", "版本历史", "打开文件历史"],
  ] as const)("uses matching labels in %s", (locale, label, versionHistory, openFileHistory) => {
    expect(translate(locale, "settings.nav.protection")).toBe(label);
    expect(translate(locale, "protection.overview.title")).toBe(label);
    expect(translate(locale, "protection.partition.versionHistory")).toBe(versionHistory);
    expect(translate(locale, "protection.overview.openHistory")).toBe(openFileHistory);
  });
});
