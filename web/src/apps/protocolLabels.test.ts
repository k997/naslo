/*
 * Protocol label vocabulary tests (naslo-mu545): the observation words are
 * localized at the presentation edge; a word outside the known set renders
 * verbatim so a newer server word is never hidden or guessed (the
 * storageLabels.ts contract, applied to the protocol faces).
 */
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { languageStore } from "../i18n.ts";
import {
  protocolAccountStatusLabel,
  protocolAvailabilityLabel,
  protocolOutcomeLabel,
  protocolPolicyLabel,
  protocolVerdictLabel,
} from "./protocolLabels.ts";

describe("protocol label vocabulary", () => {
  beforeEach(() => languageStore.getState().setLocale("en"));
  afterEach(() => languageStore.getState().setLocale("en"));

  it("localizes the known words without guessing unknown values", () => {
    languageStore.getState().setLocale("zh");
    expect(protocolAvailabilityLabel("Available")).toBe("可用");
    expect(protocolAvailabilityLabel("Unavailable")).toBe("不可用");
    expect(protocolAvailabilityLabel("Unknown")).toBe("未观测");
    expect(protocolOutcomeLabel("Served")).toBe("已服务");
    expect(protocolOutcomeLabel("NotServed")).toBe("未服务");
    expect(protocolOutcomeLabel("Valid")).toBe("有效");
    expect(protocolOutcomeLabel("Match")).toBe("一致");
    expect(protocolOutcomeLabel("Drift")).toBe("漂移");
    expect(protocolVerdictLabel("positive")).toBe("正向");
    expect(protocolVerdictLabel("undecided")).toBe("未定");
    expect(protocolPolicyLabel("absent-as-declared")).toBe("缺席且与声明一致");
    expect(protocolAccountStatusLabel("enabled")).toBe("已启用");
    // Unknown values fall back to the wire word, verbatim.
    expect(protocolAvailabilityLabel("FUTURE_STATE")).toBe("FUTURE_STATE");
    expect(protocolOutcomeLabel("FUTURE_STATE")).toBe("FUTURE_STATE");
    expect(protocolVerdictLabel("FUTURE_STATE")).toBe("FUTURE_STATE");
    expect(protocolPolicyLabel("FUTURE_STATE")).toBe("FUTURE_STATE");
    expect(protocolAccountStatusLabel("FUTURE_STATE")).toBe("FUTURE_STATE");
  });
});
