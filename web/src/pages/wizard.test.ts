/*
 * First-install wizard page tests (issue naslo-53j.3, vitest + jsdom —
 * no real browser in this environment; same choice as login.test.ts).
 * Contract: assertions bind data-testid only; every expected string is
 * read from the i18n catalog (en["wizard.*"]); fetch is stubbed and the
 * stub answers with the wire shapes pinned in api/setup.ts — every step
 * response is the FRESHEST SetupState document, which is what the page
 * must render (server = single source of truth).
 *
 * The storage-space quick-create tests (naslo-53j.4.1) pin the
 * setup_storage_space.go composition: plan (goal = the operator's choice,
 * naslo-q2qs) → create-disk or create-redundant → record {spaceUid};
 * success and typed refusal verbatim with NO record call each have a
 * dedicated test (the UI-level skip path left with the per-step buttons,
 * naslo-8n0i4 — an unanswered step is defaulted server-side at
 * completion).
 *
 * naslo-8n0i4: no per-step buttons — the ONE completion button submits
 * the typed NAS name first (refusal → the step's error box, completion
 * aborted) then POSTs /setup/complete {applyDefaults:true}.
 *
 * Call order is deterministic: mount() fires the initial state GET
 * (call 0); each test queues its step responses with mockResolvedValueOnce
 * AFTER mounting, so call N maps 1:1 to an operator action.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderWizardPage, type WizardPageHandles } from "./wizard.ts";
import type { SetupState } from "../api/setup.ts";
import { managerPath } from "../api/managerPlane.ts";
import { languageStore, en } from "../i18n.ts";
import { zh } from "../i18n.ts";
import { PREFS_SAVE_DEBOUNCE_MS, resetPrefsSyncForTests } from "../store/prefs.ts";
import { stubReauthTransport } from "../api/reauthTestSupport.ts";

vi.mock("../ui/prompt.ts", () => ({
  promptDialog: vi.fn().mockResolvedValue("reauth-password"),
  promptDialogWithAlternative: vi.fn().mockResolvedValue({ kind: "submit", value: "reauth-password" }),
}));

const fetchMock = vi.fn<(...args: unknown[]) => Promise<Response>>();

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function makeState(opts: { completed?: boolean } = {}): SetupState {
  return {
    bootstrap: "ESTABLISHED",
    nasName: { source: "" },
    timezone: { source: "" },
    network: { source: "" },
    storage: { source: "" },
    storageSpace: { source: "" },
    completed: opts.completed === true,
    updatedAt: "2026-10-05T00:00:00Z",
  };
}

let handles: WizardPageHandles | null = null;
let container: HTMLElement;

beforeEach(() => {
	stubReauthTransport(fetchMock);
  fetchMock.mockReset();
  // naslo-dy6f:上一测试武装的 savePrefs 补刷定时器(NAS/storage 等
  // 步骤成功经 flushPrefsOnce 武装的 800ms 真实 setTimeout)不随
  // handles.destroy 撤销,会在本测试的 fetch 窗口里落一笔无人预约的
  // PUT /api/v1/account/preferences,把 callAt 下标整体顶后一位——
  // 全量并行下的时序断言红即此机制。每测试开窗前清场(欢迎门 describe
  // 的 afterEach 同款清理,此处升级为文件级,覆盖全部武装路径)。
  resetPrefsSyncForTests();
  localStorage.clear();
  languageStore.getState().setLocale("en");
  document.body.innerHTML = '<div id="app"></div>';
  container = document.createElement("div");
  document.body.append(container);
});

afterEach(() => {
  handles?.destroy();
  handles = null;
  vi.unstubAllGlobals();
});

/** Mounts one wizard instance; the initial state GET answers a fresh
 * document unless the test overrides the fetch first. */
function mount(opts: { onComplete?: () => void } = {}): void {
  handles = renderWizardPage(container, opts);
}

function byTestId(testid: string): HTMLElement {
  const node = document.querySelector<HTMLElement>(`[data-testid="${testid}"]`);
  if (node === null) throw new Error(`missing [data-testid="${testid}"]`);
  return node;
}

function flush(): Promise<void> {
  return new Promise((resolve) => {
    setTimeout(resolve, 0);
  });
}

async function until(cond: () => boolean, what: string): Promise<void> {
  const deadline = Date.now() + 5000;
  for (;;) {
    let ok = false;
    try {
      ok = cond();
    } catch {
      ok = false;
    }
    if (ok) return;
    if (Date.now() > deadline) throw new Error(`timeout waiting for ${what}`);
    await new Promise((resolve) => setTimeout(resolve, 5));
  }
}

function callAt(index: number): { url: string; init: RequestInit } {
  const call = fetchMock.mock.calls[index];
  if (call === undefined) throw new Error(`no fetch call at index ${index}`);
  return { url: String(call[0]), init: call[1] as RequestInit };
}

function bodyOf(index: number): Record<string, unknown> {
  return JSON.parse(String(callAt(index).init.body)) as Record<string, unknown>;
}

describe("wizard structure (testid contract)", () => {
  it("renders the page, the steps, per-step controls and completion act (timezone/network manager-conditional, naslo-w7pju)", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    expect(byTestId("wizard-page")).toBeInstanceOf(HTMLElement);
    expect(byTestId("wizard-title").textContent).toBe(en["wizard.title"]);
    for (const step of [
      "wizard-step-nas",
      "wizard-step-timezone",
      "wizard-step-network",
      "wizard-step-storage",
      "wizard-step-space",
    ]) {
      expect(byTestId(step)).toBeInstanceOf(HTMLElement);
    }
    // naslo-w7pju:timezone/network 回归为 manager 条件步——控件在屏
    // (core-only 由裁剪隐藏,见 trimming describe)。
    expect(byTestId("wizard-tz-input")).toBeInstanceOf(HTMLInputElement);
    expect(byTestId("wizard-net-mode")).toBeInstanceOf(HTMLSelectElement);
    expect(byTestId("wizard-net-address")).toBeInstanceOf(HTMLInputElement);
    // naslo-8n0i4:每步不再有按钮——save/skip 行已从结构上移除。
    for (const gone of [
      "wizard-nas-save",
      "wizard-nas-skip",
      "wizard-tz-save",
      "wizard-tz-skip",
      "wizard-net-save",
      "wizard-net-skip",
      "wizard-storage-skip",
      "wizard-space-skip",
      "wizard-complete-defaults",
    ]) {
      expect(document.querySelector(`[data-testid="${gone}"]`), `${gone} must not render`).toBeNull();
    }
    expect(byTestId("wizard-nas-input")).toBeInstanceOf(HTMLInputElement);
    expect(byTestId("wizard-storage-reload")).toBeInstanceOf(HTMLButtonElement);
    expect(byTestId("wizard-storage-devices")).toBeInstanceOf(HTMLUListElement);
    // Storage-space quick-create step: goal choice, plan/record controls,
    // name input, option list, and the honest notices (all hidden before
    // any action).
    expect(byTestId("wizard-space-goal")).toBeInstanceOf(HTMLSelectElement);
    expect(byTestId("wizard-space-plan")).toBeInstanceOf(HTMLButtonElement);
    expect(byTestId("wizard-space-name")).toBeInstanceOf(HTMLInputElement);
    expect(byTestId("wizard-space-options")).toBeInstanceOf(HTMLUListElement);
    expect(byTestId("wizard-space-options").hidden).toBe(true);
    expect(byTestId("wizard-space-unsupported").hidden).toBe(true);
    expect(byTestId("wizard-space-empty").hidden).toBe(true);
    expect(byTestId("wizard-space-nocreate").hidden).toBe(true);
    expect(byTestId("wizard-space-mount").hidden).toBe(true);
    expect(byTestId("wizard-space-recorded").hidden).toBe(true);
    expect(byTestId("wizard-complete")).toBeInstanceOf(HTMLButtonElement);
    // Error boxes are in-place alerts.
    for (const box of [
      "wizard-error-nas",
      "wizard-error-timezone",
      "wizard-error-network",
      "wizard-error-storage",
      "wizard-error-space",
      "wizard-complete-error",
    ]) {
      expect(byTestId(box).getAttribute("role")).toBe("alert");
      expect(byTestId(box).hidden).toBe(true);
    }
    // Statuses start empty (source "" — never recorded).
    for (const status of [
      "wizard-status-nas",
      "wizard-status-timezone",
      "wizard-status-network",
      "wizard-status-storage",
      "wizard-status-space",
    ]) {
      expect(byTestId(status).textContent).toBe("");
    }
    // naslo-s5747: every step head carries a "Step n of 8" count badge
    // (8 steps: language, admin, nas, timezone, network, storage, space,
    // users); the copy comes from the catalog with {n}/{total} filled.
    for (const [n, key] of [
      ["1", "wizard-step-count-1"],
      ["2", "wizard-step-count-2"],
      ["3", "wizard-step-count-3"],
      ["4", "wizard-step-count-4"],
      ["5", "wizard-step-count-5"],
      ["6", "wizard-step-count-6"],
      ["7", "wizard-step-count-7"],
      ["8", "wizard-step-count-8"],
    ] as const) {
      expect(byTestId(key).textContent).toBe(
        en["wizard.step.count"].replace("{n}", n).replace("{total}", "8"),
      );
    }
    // naslo-s5747: the progress rail under the title — one dot per step.
    const rail = byTestId("wizard-progress");
    expect(rail.querySelectorAll(".wizard-progress-dot")).toHaveLength(8);
    // The initial probe is a plain GET on the state path.
    expect(callAt(0).url).toBe("/api/v1/setup");
    expect(callAt(0).init.method).toBe("GET");
  });

  it("prefills recorded values from the server document", async () => {
    fetchMock.mockResolvedValue(
      jsonResponse(200, {
        ...makeState(),
        nasName: { source: "SET", value: "homenas" },
        // legacy fields (naslo-39jx1): old installs may still carry them —
        // the wizard renders neither, and the values prefill nothing.
        timezone: { source: "SKIPPED" },
        network: { source: "SET", mode: "static", address: "192.168.1.10" },
      }),
    );
    mount();
    await flush();
    expect((byTestId("wizard-nas-input") as HTMLInputElement).value).toBe("homenas");
    expect((byTestId("wizard-net-mode") as HTMLSelectElement).value).toBe("static");
    expect((byTestId("wizard-net-address") as HTMLInputElement).value).toBe("192.168.1.10");
    // SKIPPED carries no value: the input stays untouched (re-submittable).
    expect((byTestId("wizard-tz-input") as HTMLInputElement).value).toBe("");
    // Server-recorded steps show their badge immediately.
    expect(byTestId("wizard-status-nas").textContent).toBe(en["wizard.step.set"]);
    expect(byTestId("wizard-status-timezone").textContent).toBe(en["wizard.step.skipped"]);
  });

  it("progress dots mirror the ledger: recorded steps fill, the first unanswered step is current (naslo-s5747)", async () => {
    fetchMock.mockResolvedValue(
      jsonResponse(200, {
        ...makeState(),
        nasName: { source: "SET", value: "homenas" },
      }),
    );
    mount();
    await flush();
    const dots = byTestId("wizard-progress").querySelectorAll<HTMLElement>(".wizard-progress-dot");
    expect(dots).toHaveLength(8);
    // 语言步默认已答(locale 自首帧即生效);初始 GET 成功证明会话,admin
    // 步随之落账;nas 已记录 → 填实;timezone 是第一个未答步 = 当前;
    // 其余未到。
    expect(dots[0]?.dataset["state"]).toBe("done");
    expect(dots[1]?.dataset["state"]).toBe("done");
    expect(dots[2]?.dataset["state"]).toBe("done");
    expect(dots[3]?.dataset["state"]).toBe("current");
    for (let i = 4; i < 8; i += 1) expect(dots[i]?.dataset["state"]).toBe("todo");
    // 每个点带步骤名 title(当前 locale 的目录文案)。
    expect(dots[1]?.title).toBe(en["wizard.step.admin.title"]);
    expect(dots[3]?.title).toBe(en["wizard.step.timezone.title"]);
  });
});

describe("NAS step (single source of truth = server document)", () => {
  // naslo-8n0i4: the typed name rides the ONE completion button — a
  // non-empty name POSTs first, then /setup/complete {applyDefaults:true};
  // an empty name simply stays unanswered (the server defaults it).
  it("completion posts the typed name first, then complete {applyDefaults:true}", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { ...makeState(), nasName: { source: "SET", value: "homenas" } }),
    );
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        state: { ...makeState({ completed: true }), nasName: { source: "SET", value: "homenas" } },
        defaultApplied: ["storage", "storageSpace"],
      }),
    );
    (byTestId("wizard-nas-input") as HTMLInputElement).value = "  homenas  ";
    byTestId("wizard-complete").click();
    await flush();
    await flush();

    expect(callAt(1).url).toBe("/api/v1/setup/nas");
    expect(callAt(1).init.method).toBe("POST");
    expect(bodyOf(1)).toEqual({ name: "homenas" });
    expect(byTestId("wizard-status-nas").textContent).toBe(en["wizard.step.set"]);
    expect(byTestId("wizard-error-nas").hidden).toBe(true);
    expect(callAt(2).url).toBe("/api/v1/setup/complete");
    expect(bodyOf(2)).toEqual({ applyDefaults: true });
    expect(byTestId("wizard-complete-error").hidden).toBe(true);
  });

  it("an EMPTY name sends no nas request: completion alone applies the server default", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        state: { ...makeState({ completed: true }), nasName: { source: "DEFAULT", value: "nas" } },
        defaultApplied: ["nasName"],
      }),
    );
    byTestId("wizard-complete").click();
    await flush();
    await flush();

    // Call 1 is the completion itself — no nas round trip for an empty
    // input; the server's defaultApplied ledger names the step.
    expect(callAt(1).url).toBe("/api/v1/setup/complete");
    expect(callAt(1).init.method).toBe("POST");
    expect(bodyOf(1)).toEqual({ applyDefaults: true });
    const applied = byTestId("wizard-defaults-applied");
    expect(applied.hidden).toBe(false);
    expect(applied.textContent).toBe(`${en["wizard.defaults.prefix"]} nasName`);
  });

  it("completion posts typed timezone and touched network before completing (manager steps, naslo-w7pju)", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { ...makeState(), timezone: { source: "SET", value: "Asia/Shanghai" } }),
    );
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { ...makeState(), network: { source: "SET", mode: "static", address: "192.168.1.10" } }),
    );
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { state: makeState({ completed: true }), defaultApplied: ["storage", "storageSpace"] }),
    );
    (byTestId("wizard-tz-input") as HTMLInputElement).value = "Asia/Shanghai";
    const mode = byTestId("wizard-net-mode") as HTMLSelectElement;
    mode.value = "static";
    mode.dispatchEvent(new Event("change"));
    (byTestId("wizard-net-address") as HTMLInputElement).value = "192.168.1.10";
    byTestId("wizard-complete").click();
    await flush();
    await flush();
    await flush();
    await flush();

    expect(callAt(1).url).toBe("/api/v1/setup/timezone");
    expect(bodyOf(1)).toEqual({ timezone: "Asia/Shanghai" });
    expect(callAt(2).url).toBe("/api/v1/setup/network");
    expect(bodyOf(2)).toEqual({ mode: "static", address: "192.168.1.10" });
    expect(callAt(3).url).toBe("/api/v1/setup/complete");
    expect(bodyOf(3)).toEqual({ applyDefaults: true });
  });

  it("an UNTOUCHED network control is never spoken for: no network POST, the completion defaults it", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        state: { ...makeState({ completed: true }), network: { source: "DEFAULT", mode: "unconfirmed" } },
        defaultApplied: ["nasName", "network", "timezone", "storage", "storageSpace"],
      }),
    );
    // The mode select rests on dhcp — but the operator never touched it.
    byTestId("wizard-complete").click();
    await flush();
    await flush();

    // Call 1 IS the completion: no nas (empty), no timezone (empty), no
    // network (untouched). The resting select value is not an answer.
    expect(callAt(1).url).toBe("/api/v1/setup/complete");
    expect(bodyOf(1)).toEqual({ applyDefaults: true });
    expect(fetchMock.mock.calls.length).toBe(2);
    const applied = byTestId("wizard-defaults-applied");
    expect(applied.textContent).toBe(
      `${en["wizard.defaults.prefix"]} nasName, network, timezone, storage, storageSpace`,
    );
  });

  it("renders a nas refusal envelope verbatim, in place, and aborts completion", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(422, {
        error: { code: "SCHEMA_INVALID", message: "setup: NAS name too weird" },
      }),
    );
    (byTestId("wizard-nas-input") as HTMLInputElement).value = "homenas";
    byTestId("wizard-complete").click();
    await flush();
    await flush();

    const errBox = byTestId("wizard-error-nas");
    expect(errBox.hidden).toBe(false);
    // The server's code+message appear byte for byte next to the localized
    // prefix — the UI never translates or rewrites a server answer (UIP).
    expect(errBox.textContent).toBe(
      `${en["error.inPlace.prefix"]} SCHEMA_INVALID — setup: NAS name too weird`,
    );
    // No new state arrived: the badge is unchanged.
    expect(byTestId("wizard-status-nas").textContent).toBe("");
    // The refused leg aborts the completion — no complete call, no
    // onComplete navigation.
    expect(fetchMock.mock.calls.length).toBe(2); // initial GET + refused nas POST
    expect(byTestId("wizard-complete-error").hidden).toBe(true);
  });
});

describe("storage step", () => {
  it("lists devices on rescan with sanitized choose testids and the raw id in data-device-id", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        devices: [
          {
            id: "dev/sda1",
            name: "/dev/sda1",
            type: "ssd",
            sizeBytes: 500107862016,
            model: "WDC WD5000",
            filesystem: "ext4",
            mounted: false,
          },
        ],
      }),
    );
    byTestId("wizard-storage-reload").click();
    await flush();

    expect(callAt(1).url).toBe("/api/v1/setup/storage");
    expect(callAt(1).init.method).toBe("GET");
    const choose = byTestId("wizard-storage-choose-dev_sda1");
    expect(choose.getAttribute("data-device-id")).toBe("dev/sda1");
    expect(choose.textContent).toBe(en["wizard.step.storage.choose"]);
    expect(byTestId("wizard-storage-devices").hidden).toBe(false);
  });

  it("choosing a device posts the RAW id and renders the state answer", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        devices: [{ id: "dev/sda1", name: "/dev/sda1", type: "ssd", sizeBytes: 1, mounted: false }],
      }),
    );
    byTestId("wizard-storage-reload").click();
    await flush();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        ...makeState(),
        storage: { source: "SET", deviceId: "dev/sda1" },
      }),
    );
    byTestId("wizard-storage-choose-dev_sda1").click();
    await flush();

    expect(callAt(2).url).toBe("/api/v1/setup/storage");
    expect(callAt(2).init.method).toBe("POST");
    expect(bodyOf(2)).toEqual({ device: "dev/sda1" });
    expect(byTestId("wizard-status-storage").textContent).toBe(en["wizard.step.set"]);
    // The chosen device's button switches to the chosen label.
    expect(byTestId("wizard-storage-choose-dev_sda1").textContent).toBe(en["wizard.step.storage.chosen"]);
  });

  it("shows a 501 verbatim in place (the step stays completable: an unanswered step is defaulted at completion)", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(501, {
        error: { code: "NOT_IMPLEMENTED", message: "storage discovery is not wired yet" },
      }),
    );
    byTestId("wizard-storage-reload").click();
    await flush();
    expect(byTestId("wizard-error-storage").textContent).toBe(
      `${en["error.inPlace.prefix"]} NOT_IMPLEMENTED — storage discovery is not wired yet`,
    );
  });
});

describe("storage-space quick-create step (naslo-53j.4.1, setup_storage_space.go)", () => {
  // Wire shapes pinned against internal/api/storage_spaces.go (plan,
  // create-disk) and setup_storage_space.go (record) — verbatim fixtures.
  const planOk = {
    goal: "SINGLE_DISK",
    coverage: "COMPLETE",
    options: [
      {
        kind: "SINGLE_DISK_HOST_FS",
        deviceMajorMinor: "8:16",
        deviceName: "sdb",
        deviceRef: "/dev/disk/by-id/wwn-A",
        expectedWwn: "wwn-A",
        expectedSerial: "serial-A",
        expectedSizeBytes: 500107862016,
        capacityBytes: 500107862016,
        fileSystem: "ext4",
        risks: ["DATA_WILL_BE_ERASED", "NO_REDUNDANCY"],
      },
    ],
  };
  const outcomeOk = {
    spaceUid: "sp-media",
    name: "media",
    management: "MANAGED",
    bindingUid: "bd-1",
    fsUuid: "fs-uuid-1",
    mountUid: "mt-1",
    mountState: "SETTLED",
    mountPoint: "/srv/spaces/media",
    fstabBackupPath: "/var/lib/naslo/fstab.backup",
  };

  function typeSpaceName(name: string): void {
    const input = byTestId("wizard-space-name") as HTMLInputElement;
    input.value = name;
    input.dispatchEvent(new Event("input"));
  }

  it("success path: plan {goal:SINGLE_DISK} → create-disk body pinned field-for-field → record {spaceUid}", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    fetchMock.mockResolvedValueOnce(jsonResponse(200, planOk)); // call 1: plan
    fetchMock.mockResolvedValueOnce(jsonResponse(200, outcomeOk)); // call 2: create-disk
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        ...makeState(),
        storageSpace: { source: "SET", spaceUid: "sp-media", name: "media" },
      }),
    ); // call 3: record
    typeSpaceName("media");
    byTestId("wizard-space-plan").click();
    await flush();
    byTestId("wizard-space-create-8_16").click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "disk format confirm");
    expect(byTestId("confirm-resource-name").textContent).toBe("media");
    expect(byTestId("confirm-message").textContent).toBe(
      en["storage.create.diskConfirm"]
        .replace("{device}", "sdb (8:16)")
        .replace("{filesystem}", "ext4"),
    );
    const confirmInput = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    confirmInput.value = "media";
    confirmInput.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await flush();

    // Plan: the goal is FIXED by the wizard (structurally single-disk).
    expect(callAt(1).url).toBe(managerPath("/api/v1/storage/spaces/plan"));
    expect(callAt(1).init.method).toBe("POST");
    expect(bodyOf(1)).toEqual({ goal: "SINGLE_DISK" });
    // Create: stable ref and available identity expectations from the plan
    // observation, plus the displayed mountPoint derivation.
    expect(callAt(2).url).toBe(managerPath("/api/v1/storage/spaces/create-disk"));
    expect(callAt(2).init.method).toBe("POST");
    expect(bodyOf(2)).toEqual({
      name: "media",
      deviceMajorMinor: "8:16",
      deviceRef: "/dev/disk/by-id/wwn-A",
      expectedWwn: "wwn-A",
      expectedSerial: "serial-A",
      expectedSizeBytes: 500107862016,
      mountPoint: "/srv/spaces/media",
      fsType: "ext4",
    });
    // Record: the outcome's uid only — the server observes the ledger row
    // before recording (the name on the badge is the LEDGER's, not ours).
    expect(callAt(3).url).toBe("/api/v1/setup/storage-space");
    expect(callAt(3).init.method).toBe("POST");
    expect(bodyOf(3)).toEqual({ spaceUid: "sp-media" });
    // The fresh state document renders: badge + ledger name verbatim.
    expect(byTestId("wizard-status-space").textContent).toBe(en["wizard.step.set"]);
    expect(byTestId("wizard-space-recorded").textContent).toBe(
      `${en["wizard.step.space.recorded.prefix"]} media`,
    );
    expect(byTestId("wizard-error-space").hidden).toBe(true);
  });

  it("the operator's goal choice rides the plan request (naslo-q2qs)", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    const goalSel = byTestId("wizard-space-goal") as HTMLSelectElement;
    // Default stays SINGLE_DISK — an untouched select keeps the
    // pre-q2qs behavior.
    expect(goalSel.value).toBe("SINGLE_DISK");
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { goal: "CAPACITY_FIRST", coverage: "COMPLETE", options: [] }),
    );
    goalSel.value = "CAPACITY_FIRST";
    byTestId("wizard-space-plan").click();
    await flush();
    expect(callAt(1).url).toBe(managerPath("/api/v1/storage/spaces/plan"));
    expect(bodyOf(1)).toEqual({ goal: "CAPACITY_FIRST" });
    expect(byTestId("wizard-space-empty").hidden).toBe(false);

    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        goal: "SINGLE_DISK_PROTECTION",
        coverage: "NONE",
        options: [],
        unsupportedReason: "GOAL_NO_REDUNDANT_BACKEND",
      }),
    );
    goalSel.value = "SINGLE_DISK_PROTECTION";
    byTestId("wizard-space-plan").click();
    await flush();
    expect(bodyOf(2)).toEqual({ goal: "SINGLE_DISK_PROTECTION" });
    // The signed reason for the refused goal renders verbatim.
    expect(byTestId("wizard-space-unsupported").hidden).toBe(false);
    expect(byTestId("wizard-space-unsupported").textContent).toBe(
      `${en["wizard.step.space.unsupported.prefix"]} GOAL_NO_REDUNDANT_BACKEND`,
    );
  });

  it("cancelling single-disk format confirmation sends no create request", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    fetchMock.mockResolvedValueOnce(jsonResponse(200, planOk));
    typeSpaceName("media");
    byTestId("wizard-space-plan").click();
    await flush();

    byTestId("wizard-space-create-8_16").click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "disk format confirm");
    expect(byTestId("confirm-message").textContent).toContain("erase all data");
    (document.querySelector('[data-testid="confirm-cancel"]') as HTMLButtonElement).click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') === null, "dialog closed");

    expect(fetchMock.mock.calls.filter((call) => String(call[0]) === managerPath("/api/v1/storage/spaces/create-disk"))).toHaveLength(0);
    expect(byTestId("wizard-space-options").hidden).toBe(false);
  });

  it("redundancy-kind options with stable member refs expose the create verb (naslo-we8x)", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    // The plan carries the selected layout, members, and stable refs; the
    // UI renders those facts and only then exposes the matching verb.
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        goal: "SINGLE_DISK_PROTECTION",
        coverage: "COMPLETE",
        options: [
          {
            kind: "MDADM_ARRAY",
            backend: "mdadm",
            layout: "MDADM_RAID1",
            usableBytes: 500107862016,
            minimumMembers: 2,
            memberMajorMinors: ["8:16", "8:32"],
            memberNames: ["sdb", "sdc"],
            memberDeviceRefs: ["/dev/disk/by-id/wwn-A", "/dev/disk/by-id/wwn-B"],
            memberExpectedWwns: ["wwn-A", "wwn-B"],
            memberExpectedSerials: ["serial-A", "serial-B"],
            memberExpectedSizeBytes: [500107862016, 500107862016],
            risks: ["DATA_WILL_BE_ERASED"],
          },
        ],
      }),
    );
    (byTestId("wizard-space-goal") as HTMLSelectElement).value = "SINGLE_DISK_PROTECTION";
    byTestId("wizard-space-plan").click();
    await flush();

    const list = byTestId("wizard-space-options");
    expect(list.hidden).toBe(false);
    expect(list.textContent).toContain("sdb");
    expect(list.textContent).toContain("MDADM_RAID1");
    expect(list.textContent).toContain("8:16");
    expect(list.textContent).toContain("8:32");
    expect(list.textContent).toContain("DATA_WILL_BE_ERASED");
    expect(byTestId("wizard-space-create-layout-MDADM_RAID1")).toBeInstanceOf(HTMLButtonElement);
    expect(byTestId("wizard-space-nocreate").hidden).toBe(true);
  });

  it("mergerfs aggregate option drives the branch face: verb waits for typed branches, body carries them (naslo-yoj9)", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        goal: "CAPACITY_FIRST",
        coverage: "COMPLETE",
        options: [
          {
            kind: "MERGERFS_MOUNT",
            backend: "mergerfs",
            layout: "MERGERFS_AGGREGATE",
            usableBytes: 0,
            minimumMembers: 2,
            risks: ["NO_REDUNDANCY"],
          },
        ],
      }),
    );
    byTestId("wizard-space-plan").click();
    await flush();

    const go = byTestId("wizard-space-create-layout-MERGERFS_AGGREGATE") as HTMLButtonElement;
    const input = byTestId("wizard-space-branches-input") as HTMLTextAreaElement;
    expect(input.value).toBe("");
    const defect = byTestId("wizard-space-branches-defect");
    expect(defect.hidden).toBe(false);
    expect(defect.textContent).toBe(
      en["storage.create.branches.minHint"].replace("{min}", "2").replace("{count}", "0"),
    );
    // A typed name alone cannot unlock the aggregate verb.
    typeSpaceName("media");
    expect(go.disabled).toBe(true);

    // One branch is below the minimum; a word-shape violation names the
    // signed token; two valid branches unlock the verb.
    input.value = "/mnt/disk1/media";
    input.dispatchEvent(new Event("input"));
    expect(go.disabled).toBe(true);
    expect(defect.textContent).toBe(
      en["storage.create.branches.minHint"].replace("{min}", "2").replace("{count}", "1"),
    );
    input.value = "/mnt/disk1/media\nmnt/disk2/media";
    input.dispatchEvent(new Event("input"));
    expect(go.disabled).toBe(true);
    expect(defect.textContent)
      .toBe(`${en["storage.create.branches.invalid"]} BRANCH_NOT_ABSOLUTE`);
    input.value = "/mnt/disk1/media\n/mnt/disk2/media";
    input.dispatchEvent(new Event("input"));
    expect(go.disabled).toBe(false);
    expect(defect.hidden).toBe(true);

    // Through the strong confirm: the message names the branches; the
    // body carries branches and NO members/fsType; the record call
    // follows the create.
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        spaceUid: "sp-media",
        name: "media",
        management: "MANAGED",
        bindingUid: "bd-4",
        fsUuid: "mfs-0123456789abcdef",
        mountUid: "mt-4",
        mountState: "APPLIED",
        mountPoint: "/srv/spaces/media",
        fstabBackupPath: "/var/lib/naslo/fstab.backup",
        backend: "mergerfs",
        layout: "MERGERFS_AGGREGATE",
        backendIdentity: "mfs-0123456789abcdef",
        deviceRef: "mfs-0123456789abcdef",
        members: ["/mnt/disk1/media", "/mnt/disk2/media"],
      }),
    );
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { ...makeState(), storageSpace: { source: "CREATED", spaceUid: "sp-media" } }),
    );
    go.click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "aggregate confirm");
    expect(byTestId("confirm-message").textContent).toBe(
      en["storage.create.mergerfsConfirm"]
        .replace("{layout}", "MERGERFS_AGGREGATE")
        .replace("{branches}", "/mnt/disk1/media, /mnt/disk2/media"),
    );
    const confirmInput = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    confirmInput.value = "media";
    confirmInput.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => fetchMock.mock.calls.some(
      (call) => String(call[0]) === managerPath("/api/v1/storage/spaces/create-redundant"),
    ), "create-redundant call");
    const createIdx = fetchMock.mock.calls.findIndex(
      (call) => String(call[0]) === managerPath("/api/v1/storage/spaces/create-redundant"),
    );
    expect(bodyOf(createIdx)).toEqual({
      name: "media",
      layout: "MERGERFS_AGGREGATE",
      branches: ["/mnt/disk1/media", "/mnt/disk2/media"],
      mountPoint: "/srv/spaces/media",
    });
  });

  it("renders plan options with product facts and risk tokens verbatim, plus the derived mount line", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    fetchMock.mockResolvedValueOnce(jsonResponse(200, planOk));
    byTestId("wizard-space-plan").click();
    await flush();
    typeSpaceName("media");
    await flush();

    const list = byTestId("wizard-space-options");
    expect(list.hidden).toBe(false);
    // Product data + frozen risk vocabulary, verbatim (逐字上屏).
    expect(list.textContent).toContain("sdb");
    expect(list.textContent).toContain("465.8 GiB");
    expect(list.textContent).toContain("ext4");
    expect(list.textContent).toContain("DATA_WILL_BE_ERASED, NO_REDUNDANCY");
    const create = byTestId("wizard-space-create-8_16");
    expect(create.getAttribute("data-device-minor")).toBe("8:16");
    expect(create.textContent).toBe(en["wizard.step.space.create"]);
    // The mount point the create will carry is displayed, never hidden.
    expect(byTestId("wizard-space-mount").hidden).toBe(false);
    expect(byTestId("wizard-space-mount").textContent).toBe(
      `${en["wizard.step.space.mount.prefix"]} /srv/spaces/media`,
    );
  });

  it("failure path: a create-disk gate refusal renders verbatim and makes NO record call", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    fetchMock.mockResolvedValueOnce(jsonResponse(200, planOk)); // call 1: plan
    fetchMock.mockResolvedValueOnce(
      jsonResponse(409, {
        error: { code: "OBSERVATION_STALE", message: "no fresh complete device scan" },
      }),
    ); // call 2: create-disk refusal
    typeSpaceName("media");
    byTestId("wizard-space-plan").click();
    await flush();
    byTestId("wizard-space-create-8_16").click();
    await until(() => document.querySelector('[data-testid="confirm-dialog"]') !== null, "disk format confirm");
    const confirmInput = document.querySelector('[data-testid="confirm-input"]') as HTMLInputElement;
    confirmInput.value = "media";
    confirmInput.dispatchEvent(new Event("input"));
    (document.querySelector('[data-testid="confirm-ok"]') as HTMLButtonElement).click();
    await until(() => !byTestId("wizard-error-space").hidden, "create refusal");

    const errBox = byTestId("wizard-error-space");
    expect(errBox.hidden).toBe(false);
    // Typed refusal, byte for byte (UIP: never rewritten, never swallowed).
    expect(errBox.textContent).toBe(
      `${en["error.inPlace.prefix"]} OBSERVATION_STALE — no fresh complete device scan`,
    );
    // Zero-effect honesty: the refusal happened on create-disk, so the
    // wizard made NO record call (3 calls: probe, plan, create).
    expect(fetchMock.mock.calls.length).toBe(3);
    expect(byTestId("wizard-status-space").textContent).toBe("");
  });

  it("single-disk traversal name is refused before anything is built or sent: signed token verbatim, zero create calls (naslo-fe1p)", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    fetchMock.mockResolvedValueOnce(jsonResponse(200, planOk)); // call 1: plan
    typeSpaceName("../escape");
    byTestId("wizard-space-plan").click();
    await flush();
    byTestId("wizard-space-create-8_16").click();
    await until(() => !byTestId("wizard-error-space").hidden, "space name refusal");

    // The name carries a path segment: the derived mount point would leave
    // /srv/spaces. The refusal is the signed defect token, rendered
    // verbatim in place — same admission as the redundant path.
    const errBox = byTestId("wizard-error-space");
    expect(errBox.hidden).toBe(false);
    expect(errBox.textContent).toBe(
      `${en["error.inPlace.prefix"]} INTERNAL — Error: space name rejected (NAME_BAD_CHAR): the derived mount point must stay inside /srv/spaces`,
    );
    // Zero-effect honesty: no create-disk body was ever built or sent
    // (2 calls: probe, plan), and nothing was recorded.
    expect(fetchMock.mock.calls.length).toBe(2);
    expect(byTestId("wizard-status-space").textContent).toBe("");
  });

  it("failure path: the plan leg's typed refusal renders verbatim and lists nothing", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(501, {
        error: {
          code: "NOT_IMPLEMENTED",
          message: "storage spaces: creation face is not wired on this deployment",
        },
      }),
    );
    byTestId("wizard-space-plan").click();
    await flush();

    expect(byTestId("wizard-error-space").textContent).toBe(
      `${en["error.inPlace.prefix"]} NOT_IMPLEMENTED — storage spaces: creation face is not wired on this deployment`,
    );
    expect(byTestId("wizard-space-options").hidden).toBe(true);
  });

  it("unsupported plan: the domain's signed reason renders verbatim with no create buttons", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        goal: "SINGLE_DISK",
        coverage: "NONE",
        options: [],
        unsupportedReason: "GOAL_NO_SINGLE_DISK_BACKEND",
      }),
    );
    byTestId("wizard-space-plan").click();
    await flush();

    const notice = byTestId("wizard-space-unsupported");
    expect(notice.hidden).toBe(false);
    // The token is the domain's answer — rendered verbatim, never mapped.
    expect(notice.textContent).toBe(
      `${en["wizard.step.space.unsupported.prefix"]} GOAL_NO_SINGLE_DISK_BACKEND`,
    );
    expect(byTestId("wizard-space-options").hidden).toBe(true);
    expect(byTestId("wizard-space-empty").hidden).toBe(true);
  });

  it("renders a goal-level refusal verbatim, separately from an empty eligible set", async () => {
    // 2026-10-21 device-class adjudication: classification is not a
    // refusal — the GOAL_PHYSICAL_QUALIFICATION_UNPROVEN token is gone;
    // goal-level refusals (whatever the domain signs) render verbatim.
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        goal: "SINGLE_DISK",
        coverage: "COMPLETE",
        options: [],
        unsupportedReason: "GOAL_NO_SINGLE_DISK_BACKEND",
      }),
    );
    byTestId("wizard-space-plan").click();
    await flush();

    const notice = byTestId("wizard-space-unsupported");
    expect(notice.hidden).toBe(false);
    expect(notice.textContent).toContain(en["wizard.step.space.unsupported.prefix"]);
    expect(notice.textContent).toContain("GOAL_NO_SINGLE_DISK_BACKEND");
    expect(byTestId("wizard-space-empty").hidden).toBe(true);
    expect(byTestId("wizard-space-options").hidden).toBe(true);
  });

  it("empty plan: goal supported but no eligible disk in the latest observation", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        goal: "SINGLE_DISK",
        coverage: "COMPLETE",
        options: [],
        // no unsupportedReason: supported but nothing eligible
      }),
    );
    byTestId("wizard-space-plan").click();
    await flush();

    expect(byTestId("wizard-space-empty").hidden).toBe(false);
    expect(byTestId("wizard-space-empty").textContent).toBe(en["wizard.step.space.empty"]);
    expect(byTestId("wizard-space-unsupported").hidden).toBe(true);
    expect(byTestId("wizard-space-options").hidden).toBe(true);
  });

  it("EXISTING_DIRECTORY goal: the registration form replaces the plan leg (naslo-zifo5)", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();

    const goal = byTestId("wizard-space-goal") as HTMLSelectElement;
    goal.value = "EXISTING_DIRECTORY";
    goal.dispatchEvent(new Event("change"));
    await flush();

    // 方案腿对该目标诚实答 GOAL_NO_DIRECTORY_IMPORT(fslocal 导入链未装
    // 配)——向导不把必拒的按钮留在屏上:查看方案隐藏,登记表单上屏。
    expect(byTestId("wizard-space-plan").hidden).toBe(true);
    expect(byTestId("wizard-space-importdir-hint").hidden).toBe(false);
    expect((byTestId("wizard-space-importdir-path") as HTMLInputElement).hidden).toBe(false);
    const register = byTestId("wizard-space-importdir-register") as HTMLButtonElement;
    expect(register.hidden).toBe(false);
    // 无名称或无路径:登记按钮禁用(零请求门槛)。
    expect(register.disabled).toBe(true);
    typeSpaceName("media");
    expect(register.disabled).toBe(true);
    (byTestId("wizard-space-importdir-path") as HTMLInputElement).value = "/mnt/disk1/media";
    byTestId("wizard-space-importdir-path").dispatchEvent(new Event("input"));
    expect(register.disabled).toBe(false);
    // 该目标不派生 /srv/spaces 挂载点:名称已填,挂载行仍隐藏。
    expect(byTestId("wizard-space-mount").hidden).toBe(true);
    // 切回单盘目标:表单退场,方案腿回来。
    goal.value = "SINGLE_DISK";
    goal.dispatchEvent(new Event("change"));
    await flush();
    expect(byTestId("wizard-space-plan").hidden).toBe(false);
    expect(byTestId("wizard-space-importdir-hint").hidden).toBe(true);
    expect(byTestId("wizard-space-importdir-register").hidden).toBe(true);
    expect(fetchMock.mock.calls.length).toBe(1); // the initial GET only — no plan read
  });

  it("registration: name+path → POST /api/v1/roots → record {spaceUid} from the observed ledger row", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    const goal = byTestId("wizard-space-goal") as HTMLSelectElement;
    goal.value = "EXISTING_DIRECTORY";
    goal.dispatchEvent(new Event("change"));
    fetchMock.mockResolvedValueOnce(
      jsonResponse(201, {
        uid: "spc-media",
        name: "media",
        path: "/mnt/disk1/media",
        provider: "fslocal",
        status: "External",
        availability: "UNKNOWN",
        createdAt: "2026-11-11T00:00:00Z",
      }),
    ); // call 1: register
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        ...makeState(),
        storageSpace: { source: "SET", spaceUid: "spc-media", name: "media" },
      }),
    ); // call 2: record
    typeSpaceName("media");
    (byTestId("wizard-space-importdir-path") as HTMLInputElement).value = "/mnt/disk1/media";
    byTestId("wizard-space-importdir-path").dispatchEvent(new Event("input"));
    byTestId("wizard-space-importdir-register").click();
    await flush();
    await flush();

    expect(callAt(1).url).toBe("/api/v1/roots");
    expect(callAt(1).init.method).toBe("POST");
    expect(bodyOf(1)).toEqual({ name: "media", path: "/mnt/disk1/media" });
    expect(callAt(2).url).toBe("/api/v1/setup/storage-space");
    expect(bodyOf(2)).toEqual({ spaceUid: "spc-media" });
    expect(byTestId("wizard-status-space").textContent).toBe(en["wizard.step.set"]);
    // 记账名来自台账观察,不是本次调用的声明。
    expect(byTestId("wizard-space-recorded").textContent).toBe(
      `${en["wizard.step.space.recorded.prefix"]} media`,
    );
    expect(byTestId("wizard-error-space").hidden).toBe(true);
  });

  it("registration refusal renders verbatim and makes NO record call", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    const goal = byTestId("wizard-space-goal") as HTMLSelectElement;
    goal.value = "EXISTING_DIRECTORY";
    goal.dispatchEvent(new Event("change"));
    fetchMock.mockResolvedValueOnce(
      jsonResponse(404, {
        error: { code: "NOT_FOUND", message: "roots: path /mnt/absent does not exist" },
      }),
    );
    typeSpaceName("media");
    (byTestId("wizard-space-importdir-path") as HTMLInputElement).value = "/mnt/absent";
    byTestId("wizard-space-importdir-path").dispatchEvent(new Event("input"));
    byTestId("wizard-space-importdir-register").click();
    await flush();
    await flush();

    expect(byTestId("wizard-error-space").textContent).toBe(
      `${en["error.inPlace.prefix"]} NOT_FOUND — roots: path /mnt/absent does not exist`,
    );
    expect(byTestId("wizard-status-space").textContent).toBe("");
    expect(fetchMock.mock.calls.length).toBe(2); // initial GET + refused register
  });

  it("renders the recorded space from the initial document (badge + ledger name)", async () => {
    fetchMock.mockResolvedValue(
      jsonResponse(200, {
        ...makeState(),
        storageSpace: { source: "SET", spaceUid: "sp-media", name: "media" },
      }),
    );
    mount();
    await flush();

    expect(byTestId("wizard-status-space").textContent).toBe(en["wizard.step.set"]);
    expect(byTestId("wizard-space-recorded").hidden).toBe(false);
    expect(byTestId("wizard-space-recorded").textContent).toBe(
      `${en["wizard.step.space.recorded.prefix"]} media`,
    );
  });
});

describe("completion act (naslo-8n0i4: ONE button — 提交已填值,其余按默认记账)", () => {
  it("an empty input posts {applyDefaults:true} alone, renders defaultApplied and fires onComplete", async () => {
    const onComplete = vi.fn();
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount({ onComplete });
    await flush();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        state: makeState({ completed: true }),
        defaultApplied: ["nasName"],
      }),
    );
    byTestId("wizard-complete").click();
    await flush();

    expect(callAt(1).url).toBe("/api/v1/setup/complete");
    expect(callAt(1).init.method).toBe("POST");
    expect(bodyOf(1)).toEqual({ applyDefaults: true });
    const applied = byTestId("wizard-defaults-applied");
    expect(applied.hidden).toBe(false);
    expect(applied.textContent).toBe(`${en["wizard.defaults.prefix"]} nasName`);
    expect(onComplete).toHaveBeenCalledTimes(1);
    expect(byTestId("wizard-complete-error").hidden).toBe(true);
  });

  it("renders a 428 refusal verbatim in the complete error box and keeps onComplete silent", async () => {
    const onComplete = vi.fn();
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount({ onComplete });
    await flush();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(428, {
        error: {
          code: "PRECONDITION_REQUIRED",
          message: "wizard steps are neither set nor skipped: storage",
        },
      }),
    );
    byTestId("wizard-complete").click();
    await flush();

    const errBox = byTestId("wizard-complete-error");
    expect(errBox.hidden).toBe(false);
    expect(errBox.textContent).toBe(
      `${en["error.inPlace.prefix"]} PRECONDITION_REQUIRED — wizard steps are neither set nor skipped: storage`,
    );
    expect(onComplete).not.toHaveBeenCalled();
    expect(byTestId("wizard-defaults-applied").hidden).toBe(true);
  });
});

describe("deployment-appropriate step trimming (naslo-7unim, §13)", () => {
  /** A Core-only deployment's state document: the server names the steps it
   * cannot honour. naslo-w7pju 部署矩阵:timezone/network 回归为 manager
   * 条件步——core-only 裁剪它们。naslo-q0k1t 存储单一入口:storageSpace
   * 不再裁剪(入口在一切形态在场),managerPlane=false 表达其形状。 */
  function coreOnlyState(): SetupState {
    return {
      ...makeState(),
      managerPlane: false,
      unavailableSteps: ["storage", "timezone", "network", "users"],
    };
  }

  it("hides exactly the steps the server reports unavailable", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, coreOnlyState()));
    mount();
    await flush();
    byTestId("wizard-welcome-start").click();

    for (const trimmed of [
      "wizard-step-timezone",
      "wizard-step-network",
      "wizard-step-storage",
      "wizard-step-users",
    ]) {
      expect(byTestId(trimmed).hidden, `${trimmed} must be trimmed`).toBe(true);
    }
    expect(byTestId("wizard-step-nas").hidden).toBe(false);
    // 存储单一入口:存储空间步在场,但呈 core-only 形状——无目标问题、
    // 无方案腿,登记表单直接上屏。
    expect(byTestId("wizard-step-space").hidden).toBe(false);
    expect(byTestId("wizard-space-goal").hidden).toBe(true);
    expect(byTestId("wizard-space-plan").hidden).toBe(true);
    expect(byTestId("wizard-space-importdir-hint").hidden).toBe(false);
    expect(byTestId("wizard-space-importdir-path").hidden).toBe(false);
    expect((byTestId("wizard-space-importdir-register") as HTMLButtonElement).hidden).toBe(false);
  });

  it("core-only registration: name+path → POST /api/v1/roots → record {spaceUid} (no plan request)", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, coreOnlyState()));
    mount();
    await flush();
    byTestId("wizard-welcome-start").click();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(201, {
        uid: "spc-media",
        name: "media",
        path: "/mnt/disk1/media",
        provider: "fslocal",
        status: "External",
        availability: "UNKNOWN",
        createdAt: "2026-11-11T00:00:00Z",
      }),
    ); // call 1: register
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        ...coreOnlyState(),
        storageSpace: { source: "SET", spaceUid: "spc-media", name: "media" },
      }),
    ); // call 2: record
    (byTestId("wizard-space-name") as HTMLInputElement).value = "media";
    byTestId("wizard-space-name").dispatchEvent(new Event("input"));
    (byTestId("wizard-space-importdir-path") as HTMLInputElement).value = "/mnt/disk1/media";
    byTestId("wizard-space-importdir-path").dispatchEvent(new Event("input"));
    byTestId("wizard-space-importdir-register").click();
    await flush();
    await flush();

    expect(callAt(1).url).toBe("/api/v1/roots");
    expect(callAt(1).init.method).toBe("POST");
    expect(bodyOf(1)).toEqual({ name: "media", path: "/mnt/disk1/media" });
    expect(callAt(2).url).toBe("/api/v1/setup/storage-space");
    expect(bodyOf(2)).toEqual({ spaceUid: "spc-media" });
    expect(byTestId("wizard-status-space").textContent).toBe(en["wizard.step.set"]);
    expect(byTestId("wizard-space-recorded").textContent).toBe(
      `${en["wizard.step.space.recorded.prefix"]} media`,
    );
    // 全程零方案请求:登记不依赖设备观察。
    expect(fetchMock.mock.calls.filter((c) => String(c[0]).endsWith("/storage/spaces/plan"))).toHaveLength(0);
  });

  it("an absent unavailableSteps/managerPlane field keeps the full wizard (older binary: no regression)", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    byTestId("wizard-welcome-start").click();

    for (const step of [
      "wizard-step-timezone",
      "wizard-step-network",
      "wizard-step-storage",
      "wizard-step-space",
      "wizard-step-users",
    ]) {
      expect(byTestId(step).hidden, `${step} must stay visible`).toBe(false);
    }
    // managerPlane 缺失按 true 回落:全目标面(goal 选择 + 方案腿在屏)。
    expect(byTestId("wizard-space-goal").hidden).toBe(false);
    expect(byTestId("wizard-space-plan").hidden).toBe(false);
  });
});

describe("local-user discovery step (naslo-hm4.4, identityUsers.ts management faces)", () => {
  const suggestions = {
    suggestions: [
      { name: "alice", uid: 1000, gid: 1000, home: "/home/alice", shell: "/bin/bash", class: "NORMAL", imported: false },
      { name: "bob", uid: 1001, gid: 1001, class: "NORMAL", imported: true, principalUid: "usr-1" },
    ],
  };

  it("loads suggestions on explicit scan only and renders import/imported buttons", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    // 扫描前:列表隐藏,空态也隐藏(naslo-8n0i4:「最近一次扫描」的
    // 空态行在扫描发生前没有说过话的资格,不在 mount 时上屏)。
    expect(byTestId("wizard-users-list").hidden).toBe(true);
    expect(byTestId("wizard-users-empty").hidden).toBe(true);

    fetchMock.mockResolvedValueOnce(jsonResponse(200, suggestions));
    byTestId("wizard-users-scan").click();
    await flush();

    expect(callAt(1).url).toBe(managerPath("/api/v1/identity/host-users/import-suggestions"));
    expect(callAt(1).init.method).toBe("GET");
    expect(byTestId("wizard-users-list").hidden).toBe(false);
    expect(byTestId("wizard-users-empty").hidden).toBe(true);
    // alice 未导入:可导入按钮;bob 已导入:按钮禁用 + Imported 标签
    // (已导入的行不是第二次导入入口)。
    const importAlice = byTestId("wizard-users-import-alice");
    expect(importAlice.getAttribute("data-user-name")).toBe("alice");
    expect(importAlice.textContent).toBe(en["wizard.step.users.import"]);
    expect((importAlice as HTMLButtonElement).disabled).toBe(false);
    const importBob = byTestId("wizard-users-import-bob");
    expect(importBob.textContent).toBe(en["wizard.step.users.imported"]);
    expect((importBob as HTMLButtonElement).disabled).toBe(true);
  });

  it("import posts the raw name then RE-READS suggestions (写后必观察)", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    fetchMock.mockResolvedValueOnce(jsonResponse(200, suggestions));
    byTestId("wizard-users-scan").click();
    await flush();

    // 导入成功后:紧接着一次 GET,刷新 imported 标注(来自服务端观察,
    // 不是本次调用的声明)。
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { uid: "usr-9", source: "LINUX_LOCAL", type: "USER", name: "alice", state: "ACTIVE", createdAt: "x" }),
    );
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        suggestions: [
          { name: "alice", uid: 1000, gid: 1000, class: "NORMAL", imported: true, principalUid: "usr-9" },
          { name: "bob", uid: 1001, gid: 1001, class: "NORMAL", imported: true, principalUid: "usr-1" },
        ],
      }),
    );
    byTestId("wizard-users-import-alice").click();
    await flush();

    expect(callAt(2).url).toBe(managerPath("/api/v1/identity/host-users/import"));
    expect(callAt(2).init.method).toBe("POST");
    // naslo-soobf:split 形态票证据走请求体位(reauth:{ticket}),头位被
    // Core→Manager 代理剥净。
    expect(bodyOf(2)).toEqual({ name: "alice", reauth: { ticket: "a".repeat(64) } });
    expect(callAt(3).url).toBe(managerPath("/api/v1/identity/host-users/import-suggestions"));
    expect(callAt(3).init.method).toBe("GET");
    const importAlice = byTestId("wizard-users-import-alice");
    expect(importAlice.textContent).toBe(en["wizard.step.users.imported"]);
    expect((importAlice as HTMLButtonElement).disabled).toBe(true);
  });

  it("renders a typed import refusal verbatim and keeps the step usable", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    fetchMock.mockResolvedValueOnce(jsonResponse(200, suggestions));
    byTestId("wizard-users-scan").click();
    await flush();

    fetchMock.mockResolvedValueOnce(
      jsonResponse(422, {
        error: { code: "UNSUPPORTED", message: 'identity: host user "alice" is a system account' },
      }),
    );
    byTestId("wizard-users-import-alice").click();
    await flush();

    const errBox = byTestId("wizard-error-users");
    expect(errBox.hidden).toBe(false);
    expect(errBox.textContent).toBe(
      `${en["error.inPlace.prefix"]} UNSUPPORTED — identity: host user "alice" is a system account`,
    );
    // 拒绝后步骤仍可用:重新扫描照常工作。
    fetchMock.mockResolvedValueOnce(jsonResponse(200, { suggestions: [] }));
    byTestId("wizard-users-scan").click();
    await flush();
    expect(byTestId("wizard-users-empty").hidden).toBe(false);
  });
});

describe("admin act (naslo-borzl: the wizard mints its own session)", () => {
  /** A 401 on the state face is the uninitialized world, not a page
   * fault: the admin step must be the answer, with no error banner. */
  function routeNoSession(): void {
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/setup/public-state") return jsonResponse(200, { initialized: false });
      if (url === "/api/v1/setup") {
        return jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "setup: wizard session required" } });
      }
      return jsonResponse(200, makeState());
    });
  }

  it("a 401 on the state face surfaces the admin step, not a page-level banner", async () => {
    routeNoSession();
    mount();
    await flush();
    // naslo-zofa1: the uninitialized world skips the welcome gate — the
    // token form is the first screen, no "Start setup" click.
    await until(() => byTestId("wizard-form").hidden === false, "form auto-revealed");
    expect(byTestId("wizard-welcome").hidden).toBe(true);

    expect(byTestId("wizard-load-error").hidden).toBe(true);
    expect(byTestId("wizard-admin-token")).toBeInstanceOf(HTMLInputElement);
    expect(byTestId("wizard-admin-password")).toBeInstanceOf(HTMLInputElement);
    // Language stays usable before the session (localStorage-only path).
    expect(byTestId("wizard-step-language").hidden).toBe(false);
    // Nothing else is offered yet: no session, no session-guarded verb.
    expect(byTestId("wizard-step-nas").hidden).toBe(true);
    expect(byTestId("wizard-step-storage").hidden).toBe(true);
    expect(byTestId("wizard-complete").closest<HTMLElement>(".wizard-complete")?.hidden).toBe(true);
    expect(byTestId("wizard-status-admin").textContent).toBe("");
  });

  it("submit posts {token,password} to /api/v1/setup/bootstrap, then proves the session by re-reading the state", async () => {
    routeNoSession();
    mount();
    await flush();
    // naslo-zofa1: the uninitialized world skips the welcome gate — the
    // token form is the first screen, no "Start setup" click.
    await until(() => byTestId("wizard-form").hidden === false, "form auto-revealed");
    expect(byTestId("wizard-welcome").hidden).toBe(true);

    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        path: "FIRST_INSTALL",
        uid: "usr-admin",
        name: "admin",
        sessionExpiresAt: "2026-11-13T00:00:00Z",
      }),
    );
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { ...makeState(), nasName: { source: "SET", value: "homenas" }, role: "ADMIN" }),
    );
    (byTestId("wizard-admin-token") as HTMLInputElement).value = "  deadbeef  ";
    (byTestId("wizard-admin-password") as HTMLInputElement).value = "correct horse battery";
    byTestId("wizard-admin-submit").click();
    await until(() => byTestId("wizard-status-admin").textContent !== "", "admin established");

    // The token rides TRIMMED and the password verbatim; the body is the
    // wire shape pinned in api/setup.ts.
    const call = fetchMock.mock.calls.find((c) => String(c[0]) === "/api/v1/setup/bootstrap");
    if (call === undefined) throw new Error("bootstrap was not called");
    expect((call[1] as RequestInit).method).toBe("POST");
    expect(JSON.parse(String((call[1] as RequestInit).body))).toEqual({
      token: "deadbeef",
      password: "correct horse battery",
    });
    // 写后必观察: the state document was re-read after the bootstrap.
    const reads = fetchMock.mock.calls.filter((c) => String(c[0]) === "/api/v1/setup");
    expect(reads.length).toBe(2);
    // The act is over: the form is replaced by the session-gated steps.
    expect(byTestId("wizard-step-admin").hidden).toBe(true);
    expect(byTestId("wizard-status-admin").textContent).toBe(en["wizard.step.admin.done"]);
    expect(byTestId("wizard-step-nas").hidden).toBe(false);
    expect((byTestId("wizard-complete").closest<HTMLElement>(".wizard-complete") as HTMLElement).hidden).toBe(false);
    expect(byTestId("wizard-status-nas").textContent).toBe(en["wizard.step.set"]);
    // One-shot credential inputs are cleared and disabled.
    expect((byTestId("wizard-admin-token") as HTMLInputElement).value).toBe("");
    expect((byTestId("wizard-admin-password") as HTMLInputElement).value).toBe("");
  });

  it("an adoption path omits the password (the server refuses one there)", async () => {
    routeNoSession();
    mount();
    await flush();
    // naslo-zofa1: the uninitialized world skips the welcome gate — the
    // token form is the first screen, no "Start setup" click.
    await until(() => byTestId("wizard-form").hidden === false, "form auto-revealed");
    expect(byTestId("wizard-welcome").hidden).toBe(true);

    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { path: "ADOPT_EXISTED", uid: "usr-admin", name: "admin", sessionExpiresAt: "x" }),
    );
    fetchMock.mockResolvedValueOnce(jsonResponse(200, makeState()));
    (byTestId("wizard-admin-token") as HTMLInputElement).value = "deadbeef";
    byTestId("wizard-admin-submit").click();
    await until(() => byTestId("wizard-step-admin").hidden, "admin established");

    const call = fetchMock.mock.calls.find((c) => String(c[0]) === "/api/v1/setup/bootstrap");
    if (call === undefined) throw new Error("bootstrap was not called");
    expect(JSON.parse(String((call[1] as RequestInit).body))).toEqual({ token: "deadbeef" });
  });

  it("a typed refusal renders verbatim in the step box and the act stays retryable", async () => {
    routeNoSession();
    mount();
    await flush();
    // naslo-zofa1: the uninitialized world skips the welcome gate — the
    // token form is the first screen, no "Start setup" click.
    await until(() => byTestId("wizard-form").hidden === false, "form auto-revealed");
    expect(byTestId("wizard-welcome").hidden).toBe(true);

    fetchMock.mockResolvedValueOnce(
      jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "bootstrap: token expired" } }),
    );
    (byTestId("wizard-admin-token") as HTMLInputElement).value = "deadbeef";
    byTestId("wizard-admin-submit").click();
    await until(() => !byTestId("wizard-error-admin").hidden, "admin refusal");

    expect(byTestId("wizard-error-admin").textContent).toBe(
      `${en["error.inPlace.prefix"]} UNAUTHORIZED — bootstrap: token expired`,
    );
    // The form is still up: the operator can correct the token and retry.
    expect(byTestId("wizard-step-admin").hidden).toBe(false);
    expect(byTestId("wizard-step-nas").hidden).toBe(true);
    expect((byTestId("wizard-admin-submit") as HTMLButtonElement).disabled).toBe(false);

    // Retry after correcting the token.
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { path: "FIRST_INSTALL", uid: "usr-admin", name: "admin", sessionExpiresAt: "x" }),
    );
    fetchMock.mockResolvedValueOnce(jsonResponse(200, makeState()));
    (byTestId("wizard-admin-token") as HTMLInputElement).value = "cafebabe";
    byTestId("wizard-admin-submit").click();
    await until(() => byTestId("wizard-status-admin").textContent !== "", "admin established on retry");
    expect(byTestId("wizard-error-admin").hidden).toBe(true);
    expect(byTestId("wizard-step-nas").hidden).toBe(false);
  });

  it("a NON-401 state read never invents the token form: the page-level refusal stands", async () => {
    // Only an observed 401 proves "no session — start with the token act".
    // A backend fault is not evidence of an uninitialized box; offering
    // the token form there would render a world the server never stated.
    fetchMock.mockImplementation(async (input: unknown) => {
      const url = String(input);
      if (url === "/api/v1/setup") {
        return jsonResponse(500, { error: { code: "INTERNAL", message: "db down" } });
      }
      return jsonResponse(200, makeState());
    });
    mount();
    await flush();
    await flush();
    // 非认证失败的世界:表单(语言步+页面级拒绝)直接在屏——welcome 门
    // 扣住到探测应答,错误不再藏在门后。
    await until(() => byTestId("wizard-form").hidden === false, "form visible in the error world");
    expect(byTestId("wizard-welcome").hidden).toBe(true);

    expect(byTestId("wizard-step-admin").hidden).toBe(true);
    expect(byTestId("wizard-load-error").hidden).toBe(false);
    expect(byTestId("wizard-load-error").textContent).toBe(
      `${en["error.inPlace.prefix"]} INTERNAL — db down`,
    );
  });

  it("a session that already exists never shows the token form (a completed wizard re-opened by F5)", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    byTestId("wizard-welcome-start").click();
    expect(byTestId("wizard-step-admin").hidden).toBe(true);
    expect(byTestId("wizard-step-nas").hidden).toBe(false);
    // Zero bootstrap calls: the act is not offered, let alone fired.
    expect(fetchMock.mock.calls.filter((c) => String(c[0]) === "/api/v1/setup/bootstrap")).toHaveLength(0);
  });

  it("the uninitialized world never renders the welcome gate at all (zero-click entry)", async () => {
    routeNoSession();
    mount();
    await flush();
    await until(() => byTestId("wizard-form").hidden === false, "form auto-revealed");

    // welcome 从未显示过:它是已建立会话世界(向导中途 F5)的重入屏,
    // 未初始化世界直接落在令牌步(用户裁决「直接要求输入 token」)。
    expect(byTestId("wizard-welcome").hidden).toBe(true);
    expect(byTestId("wizard-step-admin").hidden).toBe(false);
    expect(byTestId("wizard-step-language").hidden).toBe(false);
    // 零额外请求:进入表单不产生任何调用(初始 GET 之外)。
    expect(fetchMock.mock.calls.length).toBe(1);
  });

  it("switching the language BEFORE the admin act never sends a PUT (a 401 there used to tear the wizard down to login)", async () => {
    // 实机复现的连带缺陷:语言步站在 Admin 步之前,旧实现无条件
    // savePrefs——无会话的 PUT 必然 401,而那条 401 未豁免全局 401 事件,
    // 路由把整个向导拆成登录页。会话前只落 localStorage,真值由会话建立
    // 点补刷(flushPrefsOnce),不制造会话死亡信号。
    routeNoSession();
    mount();
    await flush();
    // naslo-zofa1: the uninitialized world skips the welcome gate — the
    // token form is the first screen, no "Start setup" click.
    await until(() => byTestId("wizard-form").hidden === false, "form auto-revealed");
    expect(byTestId("wizard-welcome").hidden).toBe(true);

    vi.useFakeTimers();
    try {
      const select = byTestId("language-selector") as HTMLSelectElement;
      select.value = "zh";
      select.dispatchEvent(new Event("change"));
      vi.advanceTimersByTime(PREFS_SAVE_DEBOUNCE_MS);
    } finally {
      vi.useRealTimers();
    }
    await flush();
    await flush();

    expect(localStorage.getItem("naslo.locale")).toBe("zh");
    expect(languageStore.getState().locale).toBe("zh");
    expect(
      fetchMock.mock.calls.filter((c) => String(c[0]) === "/api/v1/account/preferences"),
    ).toHaveLength(0);
  });
});

describe("welcome gate + language step (naslo-berf)", () => {
  afterEach(() => {
    // 语言步会武装 savePrefs 的节流定时器;不清理会漏进后续测试的
    // fetch 计数(与 store 侧 resetPrefsSyncForTests 的用途一致)。
    resetPrefsSyncForTests();
  });

  /** 第一条匹配该 URL 的 fetch 调用(不预设调用序——prefs 同步与
   * setup 步骤的先后由操作者动作决定)。 */
  function callWhereUrl(url: string): { url: string; init: RequestInit } {
    const found = fetchMock.mock.calls.find((c) => String(c[0]) === url);
    if (found === undefined) throw new Error(`no fetch call to ${url}`);
    return { url: String(found[0]), init: found[1] as RequestInit };
  }

  function startSetup(): void {
    byTestId("wizard-welcome-start").click();
  }

  function chooseLocale(value: string): void {
    const select = byTestId("language-selector") as HTMLSelectElement;
    select.value = value;
    select.dispatchEvent(new Event("change"));
  }

  it("welcome is the unpersisted first screen: 开始 reveals the form, a fresh mount opens on it again", async () => {
    // 本测试挂载两次,各自都要完整读一次状态文档——mockImplementation
    // 每次给新鲜 Response(mockResolvedValue 的共享实例 body 只能读一次,
    // 第二次挂载的 GET 会读出 "already been read" 打成 INTERNAL)。
    fetchMock.mockImplementation(async () => jsonResponse(200, makeState()));
    mount();
    await flush();
    // 首屏:welcome 可见,门后的表单整体隐藏(包括完成动作)。
    expect(byTestId("wizard-welcome").hidden).toBe(false);
    expect(byTestId("wizard-form").hidden).toBe(true);
    expect(byTestId("wizard-welcome-title").textContent).toBe(en["wizard.welcome.title"]);
    expect(byTestId("wizard-welcome-body").textContent).toBe(en["wizard.welcome.body"]);
    expect(byTestId("wizard-welcome-start").textContent).toBe(en["wizard.welcome.start"]);
    // 无持久化:除初始状态 GET 外零请求——welcome 不写任何后端状态。
    expect(fetchMock.mock.calls.length).toBe(1);

    startSetup();
    expect(byTestId("wizard-welcome").hidden).toBe(true);
    expect(byTestId("wizard-form").hidden).toBe(false);
    // 开始也不产生任何请求(两步均无需后端状态)。
    expect(fetchMock.mock.calls.length).toBe(1);

    // 重新挂载:仍从 welcome 开始(门是 mount 内的展示态,永不落盘)。
    handles?.destroy();
    mount();
    await flush();
    expect(byTestId("wizard-welcome").hidden).toBe(false);
    expect(byTestId("wizard-form").hidden).toBe(true);
  });

  it("step order is pinned: welcome → language → nas → timezone → network → storage → space → users → complete", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    startSetup();

    // 既有裁决步序(qna/04 D10/D11)的相对顺序逐对钉死,语言步只插在
    // 最前(既有五步零改动:顺序、testid、语义都原样)。
    const order = [
      "wizard-welcome",
      "wizard-step-language",
      "wizard-step-nas",
      "wizard-step-timezone",
      "wizard-step-network",
      "wizard-step-storage",
      "wizard-step-space",
      "wizard-step-users",
      "wizard-complete",
    ];
    for (let i = 0; i < order.length - 1; i += 1) {
      const a = byTestId(order[i]!);
      const b = byTestId(order[i + 1]!);
      const following = a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING;
      expect(following, `${order[i]} must precede ${order[i + 1]}`).toBeTruthy();
    }
    // 语言步控件:共享 selector(testid language-selector)+ 即时切换提示。
    expect(byTestId("language-selector")).toBeInstanceOf(HTMLSelectElement);
    expect(byTestId("wizard-language-hint").textContent).toBe(en["wizard.step.language.hint"]);
  });

  it("choosing 简体中文 switches instantly (store + localStorage + rendered copy) and syncs the server after the debounce", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    startSetup();

    vi.useFakeTimers();
    try {
      chooseLocale("zh");
      // 即时生效:store、localStorage(naslo.locale)与已渲染文案同拍。
      expect(languageStore.getState().locale).toBe("zh");
      expect(localStorage.getItem("naslo.locale")).toBe("zh");
      expect(byTestId("wizard-title").textContent).toBe(zh["wizard.title"]);
      // naslo-s5747: the count badges re-render in the new locale too
      // ({n}/{total} are filled client-side, riding renderState's pass).
      expect(byTestId("wizard-step-count-3").textContent).toBe(
        zh["wizard.step.count"].replace("{n}", "3").replace("{total}", "8"),
      );
      expect(byTestId("wizard-welcome-title").textContent).toBe(zh["wizard.welcome.title"]);
      // naslo-6sw6 姿势:store 已落 localStorage;服务端同步走既有
      // savePrefs 节流,在窗口结束后发出一次 PUT。
      vi.advanceTimersByTime(PREFS_SAVE_DEBOUNCE_MS);
    } finally {
      vi.useRealTimers();
    }
    await flush();

    const put = callWhereUrl("/api/v1/account/preferences");
    expect(put.init.method).toBe("PUT");
    expect(JSON.parse(String(put.init.body))).toEqual({ locale: "zh" });
    // setup 面零改动:初始状态 GET 照旧是唯一 setup 请求。
    expect(callWhereUrl("/api/v1/setup").init.method).toBe("GET");
  });

  it("a refused prefs sync keeps localStorage authoritative and never blind-retries (naslo-6sw6)", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    startSetup();

    fetchMock.mockResolvedValueOnce(
      jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "account: session required" } }),
    );
    vi.useFakeTimers();
    try {
      chooseLocale("zh");
      vi.advanceTimersByTime(PREFS_SAVE_DEBOUNCE_MS);
    } finally {
      vi.useRealTimers();
    }
    await flush();

    // 诚实降级:localStorage 仍是真值(向导内文案保持 zh),不重试。
    expect(localStorage.getItem("naslo.locale")).toBe("zh");
    expect(languageStore.getState().locale).toBe("zh");
    expect(
      fetchMock.mock.calls.filter((c) => String(c[0]) === "/api/v1/account/preferences").length,
    ).toBe(1);
    await flush();
    await flush();
    expect(
      fetchMock.mock.calls.filter((c) => String(c[0]) === "/api/v1/account/preferences").length,
    ).toBe(1);
  });

  it("缺口修复: 会话前选定的语言在向导内首个步骤成功后补刷一次 {locale} 到偏好面", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    startSetup();

    // 语言步先于会话(bootstrap 会话在 Admin 步才铸造):PUT 401 落空,
    // localStorage 仍为真值(既有诚实降级,上一条钉测语义不变)。
    fetchMock.mockResolvedValueOnce(
      jsonResponse(401, { error: { code: "UNAUTHORIZED", message: "account: session required" } }),
    );
    vi.useFakeTimers();
    try {
      chooseLocale("zh");
      vi.advanceTimersByTime(PREFS_SAVE_DEBOUNCE_MS);
    } finally {
      vi.useRealTimers();
    }
    await flush();
    expect(localStorage.getItem("naslo.locale")).toBe("zh");

    // 会话在向导之外建立(Admin/bootstrap 步)。向导内首个步骤 POST 成功
    // 即是会话已建立的可靠证明(setup.go guard 只放行会话内请求)——此刻
    // 把 localStorage 真值补刷到偏好面,desktop 首挂 loadPrefs 才能读回
    // 同一 locale(server-wins)。注意步骤响应必须用 Once 给新鲜 Response
    // (共享实例的 body 只能读一次,"already been read" 会把步骤打成
    // INTERNAL 拒绝,补刷根本不会发生)。
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { ...makeState(), nasName: { source: "SET", value: "homenas" } }),
    );
    (byTestId("wizard-nas-input") as HTMLInputElement).value = "homenas";
    vi.useFakeTimers();
    try {
      byTestId("wizard-complete").click();
      // 假时钟下无待触发定时器时 advanceTimersByTimeAsync 不抽
      // microtask;显式逐拍抽干,直到步骤续链跑完、补刷节流定时器武装
      // (getTimerCount 0→1)。不睡眠:武装失败则循环耗尽、断言红。
      for (let i = 0; i < 100 && vi.getTimerCount() === 0; i += 1) {
        await Promise.resolve();
      }
      expect(vi.getTimerCount()).toBe(1);
      vi.advanceTimersByTime(PREFS_SAVE_DEBOUNCE_MS);
    } finally {
      vi.useRealTimers();
    }
    await flush();

    const puts = fetchMock.mock.calls.filter((c) => String(c[0]) === "/api/v1/account/preferences");
    expect(puts.length).toBe(2); // 语言步 401 一次 + 会话后补刷一次
    const flushInit = puts[1]![1] as RequestInit;
    expect(flushInit.method).toBe("PUT");
    expect(JSON.parse(String(flushInit.body))).toEqual({ locale: "zh" });

    // 只补刷一次:后续步骤成功不再触发(存储设备选择 = 一次 runStep)。
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { devices: [{ id: "dev/sda1", name: "/dev/sda1", type: "ssd", sizeBytes: 1, mounted: false }] }),
    );
    byTestId("wizard-storage-reload").click();
    await flush();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { ...makeState(), storage: { source: "SET", deviceId: "dev/sda1" } }),
    );
    byTestId("wizard-storage-choose-dev_sda1").click();
    await flush();
    await flush();
    expect(
      fetchMock.mock.calls.filter((c) => String(c[0]) === "/api/v1/account/preferences").length,
    ).toBe(2);
  });

  it("existing steps work unchanged behind the gate (completion still posts the typed NAS name)", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    startSetup();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { ...makeState(), nasName: { source: "SET", value: "homenas" } }),
    );
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, {
        state: { ...makeState({ completed: true }), nasName: { source: "SET", value: "homenas" } },
        defaultApplied: [],
      }),
    );
    (byTestId("wizard-nas-input") as HTMLInputElement).value = "homenas";
    byTestId("wizard-complete").click();
    await flush();
    await flush();

    // 调用序不受门影响:call 0 是初始 GET,call 1 是 NAS 提交(随完成
    // 按钮携带,naslo-8n0i4),call 2 是完成动作。
    expect(callAt(1).url).toBe("/api/v1/setup/nas");
    expect(bodyOf(1)).toEqual({ name: "homenas" });
    expect(callAt(2).url).toBe("/api/v1/setup/complete");
    expect(bodyOf(2)).toEqual({ applyDefaults: true });
    expect(byTestId("wizard-status-nas").textContent).toBe(en["wizard.step.set"]);
  });
});

/*
 * naslo-dy6f 取证钉(2026-10-13):全量并行下 wizard.test.ts:840 曾 3 例
 * 红(callAt(2) 断言失败)。机制 = 步骤成功武装的 savePrefs 补刷定时器
 * (flushPrefsOnce → PREFS_SAVE_DEBOUNCE_MS=800ms 真实 setTimeout)跨测试
 * 存活,在后续测试的活跃窗口触发,把一笔无人预约的 PUT
 * /api/v1/account/preferences 打进该测试的 fetchMock——callAt 下标整体
 * 后移,时序断言红。两测结构复刻同一事件序:上一测试武装(并驻留使触
 * 发点落进下一测试的活跃窗口),下一测试断言自身窗口零污染。
 */
describe("naslo-dy6f 取证钉:步骤成功武装的 savePrefs 补刷定时器不得跨测试污染 fetch 窗口", () => {
  it("arms the flushPrefsOnce debounce via a successful NAS step (the completion button's value leg)", async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    fetchMock.mockResolvedValueOnce(
      jsonResponse(200, { ...makeState(), nasName: { source: "SET", value: "homenas" } }),
    );
    (byTestId("wizard-nas-input") as HTMLInputElement).value = "homenas";
    byTestId("wizard-complete").click();
    await flush();
    expect(callAt(1).url).toBe("/api/v1/setup/nas");
    // 驻留到武装点之后:确保 800ms 定时器的触发点落进下一个测试的
    // 活跃窗口(而非测试间隙的钩子区,那里既钉不住也归因不明)。
    await new Promise((resolve) => setTimeout(resolve, 50));
  });

  it("the stray debounce PUT never lands in a later test's fetch window", async () => {
    // 上一测试武装的定时器在本测试窗口内触发(武装点 +800ms,本测试
    // 驻留 900ms 全程覆盖)。钉的语义:任何测试的 fetch 窗口里不得出现
    // 无人预约的偏好面写入。
    await new Promise((resolve) => setTimeout(resolve, PREFS_SAVE_DEBOUNCE_MS + 100));
    expect(
      fetchMock.mock.calls,
      "stray savePrefs debounce PUT polluted this test's fetch window (naslo-dy6f): cross-test timer shifts callAt indices",
    ).toEqual([]);

    // 同窗内继续正常工作:首个调用必须仍是初始状态 GET——这是 840 行
    // callAt 序断言红的机制级钉法(多余调用顶掉下标)。
    fetchMock.mockResolvedValue(jsonResponse(200, makeState()));
    mount();
    await flush();
    expect(callAt(0).url).toBe("/api/v1/setup");
    expect(callAt(0).init.method).toBe("GET");
  });
});
