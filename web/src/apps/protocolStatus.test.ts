/*
 * 协议状态语义测试(naslo-gn1de)。
 *
 * 钉住的是「一条证据轴在 2×2 状态格里的 tone 与短结论」——这是视觉传达
 * 正确性的唯一机器可验部分:用户看到的颜色/字形是否与事实相符。
 *
 * 关键语义(实机截图发现并修正):
 *   - 「尚未生成」「空文件」是首次落地前的诚实状态 → **灰色未配置**,
 *     不是黄色待确认(黄色会让人以为出了问题);
 *   - 「被外部修改」是真异常 → 红色;
 *   - 真未知(outcome=Unknown,无任何可归类线索)→ 黄色待确认;
 *   - 任何未知组合都不得回退成英文原文。
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { axisStatus, occupancyStatus } from "./protocolStatus.ts";
import { en } from "../i18n.ts";


afterEach(() => {
  vi.unstubAllGlobals();
});

describe("evidence-axis status (visual tone)", () => {
  it("未生成(never been rendered)= 灰 unconfigured,不是黄 pending", () => {
    const s = axisStatus(
      "StructUnknown",
      "the managed file has never been rendered (first landing); no structural evidence exists yet",
    );
    expect(s.tone).toBe("unconfigured");
    expect(s.short).toBe(en["protocols.short.notCreated"]);
    // 取证原文仍在 technical,不进短结论。
    expect(s.short).not.toContain("never been rendered");
    expect(s.technical.join(" ")).toContain("never been rendered");
  });

  it("空文件(file bytes are empty)= 灰 unconfigured", () => {
    const s = axisStatus("StructUnknown", "file bytes are empty: nothing was read back");
    expect(s.tone).toBe("unconfigured");
    expect(s.short).toBe(en["protocols.short.empty"]);
  });

  it("被外部修改 = 红 error", () => {
    const s = axisStatus("Drift", "config.xml rewritten outside NAS");
    expect(s.tone).toBe("error");
    expect(s.short).toBe(en["protocols.short.changedOutside"]);
  });

  it("匹配/有效/已服务 = 绿 ok", () => {
    for (const outcome of ["Match", "Valid", "Served", "Reachable"]) {
      expect(axisStatus(outcome, undefined).tone, outcome).toBe("ok");
    }
  });

  it("真未知(无任何线索)= 黄 pending,短结论是「待确认」", () => {
    const s = axisStatus("Unknown", undefined);
    expect(s.tone).toBe("pending");
    expect(s.short).toBe(en["protocols.short.unknown"]);
  });

  it("未知组合绝不回退成英文原文", () => {
    const weird = "some future backend says something unexpected";
    const s = axisStatus("SomeFutureWord", weird);
    expect(s.tone).toBe("pending");
    expect(s.short).not.toContain("some future backend");
    expect(s.shown).not.toContain("some future backend");
    expect(s.technical.join(" ")).toContain("some future backend");
  });

  it("Invalid / NotServed / Unreachable = 红 error", () => {
    for (const outcome of ["Invalid", "NotServed", "Unreachable"]) {
      expect(axisStatus(outcome, undefined).tone, outcome).toBe("error");
    }
  });
});

describe("port occupancy status", () => {
  it("端口被占用 = 黄 pending(事实,不是失败)", () => {
    const s = occupancyStatus(true);
    expect(s.tone).toBe("pending");
    expect(s.short).toBe(en["protocols.short.portsTaken"]);
  });

  it("端口空闲 = 绿 ok", () => {
    expect(occupancyStatus(false).tone).toBe("ok");
  });
});
