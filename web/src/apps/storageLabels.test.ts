import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { languageStore } from "../i18n.ts";
import { storageAvailabilityLabel, storageManagementLabel } from "./storageLabels.ts";

describe("storage status labels", () => {
  beforeEach(() => languageStore.getState().setLocale("en"));
  afterEach(() => languageStore.getState().setLocale("en"));

  it("localizes the known management and availability words without guessing unknown values", () => {
    languageStore.getState().setLocale("zh");

    expect(storageManagementLabel("Managed")).toBe("已纳管");
    expect(storageManagementLabel("External")).toBe("外部空间");
    expect(storageAvailabilityLabel("Available")).toBe("可用");
    expect(storageAvailabilityLabel("Unavailable")).toBe("不可用");
    expect(storageAvailabilityLabel("Unknown")).toBe("未观测");
    expect(storageManagementLabel("FUTURE_STATE")).toBe("FUTURE_STATE");
    expect(storageAvailabilityLabel("FUTURE_STATE")).toBe("FUTURE_STATE");
  });
});
