/*
 * Player view (§5.10 Player / 恢复播放 / 播放错误处理 / 音轨字幕画质;
 * §5.7–§5.9 chain).
 *
 * The playback chain, pinned to the wire (api/media.ts):
 *   1. prepare  POST /api/media/playback/{id}/prepare — the player
 *      reports CLIENT capabilities; the server builds the DeviceProfile
 *      (§5.7). The plan's resourceUrl is a Naslo TICKET route (§5.8) —
 *      carried VERBATIM into <video src>; the browser issues its own
 *      Range requests and the gateway answers 200/206 (media.go
 *      serveResource passes Range through). The browser never sees a
 *      Jellyfin token or URL.
 *   2. start    POST .../start — sent when the resource is confirmed
 *      reachable (loadedmetadata), with positionTicks = the resume
 *      target that was requested.
 *   3. progress POST .../progress — every PROGRESS_INTERVAL_MS and on
 *      pause/play/volumechange/seeked; positionTicks is read from the
 *      element, never guessed.
 *   4. stop     POST .../stop — on teardown (view switch, window close)
 *      and pagehide, and on a quality switch (the old session ends before
 *      the new prepare — one play session per plan).
 *
 * Quality switching (jellyfin-web playersettingsmenu parity): the menu
 * sets maxBitrate on a RE-PREPARE at the element's current position —
 * stop(old playSessionId) → prepare(maxBitrate, startTimeTicks=current)
 * → start(new playSessionId). Session continuity lives upstream (§5.9:
 * Jellyfin state is the source of truth); the client never reuses a dead
 * session id.
 *
 * Playback speed is pure client-side (video.playbackRate); positionTicks
 * keep reflecting the element's real time, so reports stay honest.
 *
 * Track pickers (audio/subtitle, naslo-6xx.6.2 consumption): the item
 * DETAIL face (fetched below for the name) carries the optional streams
 * projection — the selector inventory. When the wire carries streams, the
 * settings panel renders an audio picker (default = the upstream
 * IsDefault stream) and a subtitle picker (Off = upstream -1,
 * playbackmanager behavior evidence; the element plays no subtitles until
 * one is delivered). A pick's WIRE SURFACES (naslo-w2uw): the §5.9 report
 * carries the indices on every report from then on (§5.9 至少保持; the
 * switch verb itself is a progress report — a refusal surfaces verbatim
 * in place), and the picked indices ride the NEXT prepare (media.go
 * MediaPlaybackRequest.audioStreamIndex/subtitleStreamIndex — the
 * quality-changed rebuild, upstream changeStream parity at the current
 * position). The pickers' DEFAULTS (IsDefault audio / subtitles Off) set
 * only the report state, never the prepare — a playback nobody picked
 * tracks for keeps the historical prepare body byte-for-byte. Items
 * without a streams inventory render no pickers (the phase-1 face).
 *
 * Version selection (naslo-w2uw): the item DETAIL face's version picker
 * navigates here with the picked mediaSourceId; every prepare of the
 * session (initial and quality rebuilds alike) narrows to that source
 * (the integration face pins the typed refusal when the upstream answer
 * lacks it — no silent fallback to the default-order source).
 *
 * Resume: startTicks comes from the server's UserData projection
 * (item.playbackPositionTicks — itemDetailView); "start over" is 0. The
 * element seeks to ticksToSeconds(startTicks) on loadedmetadata.
 *
 * Up next / auto-play (naslo-6xx.35; upstream UpNextDialog semantics as
 * behavior evidence — jellyfin-web shows the dialog in the last 30–40s
 * of an Episode and advances only on a NATURAL end, never on a user
 * stop): Naslo pins the trigger to the element's `ended` event and only
 * for an Episode that carries a seriesId. On ended the session's stop
 * report rides the wire FIRST (§5.9: upstream's played state is as fresh
 * as this session allows), then the series-scoped next-up query
 * (?seriesId=&limit=1 — the server excludes resumable entries, so a
 * naturally-finished episode never comes back as its own next-up; an
 * answer naming the SAME episode is refused as a mis-queue guard, since
 * 误连播比不连播更伤用户). A found next episode starts a CONSERVATIVE
 * countdown overlay (cancellable; a user restart — the element's `play`
 * event — cancels too); expiry navigates to the next episode at 0.
 *
 * Error handling: a prepare refusal renders the server's answer verbatim
 * (formatRefusal); a media element error renders the player error copy
 * plus the browser's MediaError code number verbatim (product data).
 */
import { t, languageStore } from "../../i18n.ts";
import { el } from "../../ui/dom.ts";
import {
  fetchMediaItem,
  fetchMediaNextUp,
  prepareMediaPlayback,
  reportMediaPlaybackProgress,
  startMediaPlayback,
  stopMediaPlayback,
  type MediaItem,
  type MediaItemsPage,
  type MediaPlaybackPlan,
  type MediaStream,
} from "../../api/media.ts";
import { showMediaFailureOrRefusalLayered, openAdminSurface } from "./errorStates.ts";
import { ticksToSeconds } from "./format.ts";
import type { MediaViewContext } from "./mediaApp.ts";

export interface PlayerViewHandle {
  teardown: () => void;
}

/** Progress report cadence (§5.9 周期进度). Exported for tests. */
export const PROGRESS_INTERVAL_MS = 10_000;

/** Quality menu (jellyfin-web playersettingsmenu parity: id = bitrate,
 * 0 = automatic/no client limit). Values are client-side capability
 * numbers, NOT upstream vocabulary. */
export const QUALITY_OPTIONS: ReadonlyArray<{ key: Parameters<typeof t>[0]; bitrate: number }> = [
  { key: "media.player.quality.auto", bitrate: 0 },
  { key: "media.player.quality.20mbps", bitrate: 20_000_000 },
  { key: "media.player.quality.10mbps", bitrate: 10_000_000 },
  { key: "media.player.quality.4mbps", bitrate: 4_000_000 },
];

/** Playback speed options (client-side playbackRate; no wire surface). */
export const SPEED_OPTIONS: ReadonlyArray<{ key: Parameters<typeof t>[0]; rate: number }> = [
  { key: "media.player.speed.050", rate: 0.5 },
  { key: "media.player.speed.075", rate: 0.75 },
  { key: "media.player.speed.100", rate: 1 },
  { key: "media.player.speed.125", rate: 1.25 },
  { key: "media.player.speed.150", rate: 1.5 },
  { key: "media.player.speed.200", rate: 2 },
];

/** The subtitle picker's "Off" report value — upstream's convention for
 * clearing subtitles (behavior evidence: the pinned jellyfin-web
 * reference reports SubtitleStreamIndex -1; playbackmanager.js:1547). */
export const SUBTITLE_OFF = -1;

/**
 * The up-next countdown default (naslo-6xx.35), in seconds. CONSERVATIVE
 * CONSTANT, deliberately shorter than upstream's pre-end dialog window
 * (jellyfin-web shows the UpNextDialog 30–40s BEFORE the end and
 * advances at the natural end when the user config enables autoplay):
 * Naslo has no user preference face yet, so the overlay always appears
 * and the countdown is the mis-fire brake — a post-END countdown the
 * user can cancel (误连播比不连播更伤用户). Tests inject a shorter one.
 */
export const NEXT_EPISODE_COUNTDOWN_SECONDS = 10;

/** Up-next overlay options (injection seam for the countdown length;
 * absent = the conservative production default). */
export interface PlayerUpNextOptions {
  nextEpisodeCountdownSeconds?: number;
}

/** One stream's picker label: the upstream display strings are product
 * data (verbatim); codec/language are the bare-projection fallback. */
export function streamLabel(s: MediaStream): string {
  if (s.displayTitle !== undefined && s.displayTitle !== "") return s.displayTitle;
  if (s.title !== undefined && s.title !== "") return s.title;
  return [s.language, s.codec]
    .filter((p) => p !== undefined && p !== "")
    .join(" · ");
}

/** The playback selection the navigation hands this player (naslo-w2uw):
 * the detail face's version pick (mediaSourceId) and any track picks that
 * must ride the next prepare. All optional; absent = the historical
 * default behavior (upstream default-order source, default tracks). */
export interface PlayerSelection {
  mediaSourceId?: string;
  audioStreamIndex?: number;
  subtitleStreamIndex?: number;
}

/** The static capability half of the prepare report: what THIS player
 * (a browser <video>) can consume as progressive media. hls=false for
 * phase 1 (the plan's method decides DirectPlay/Transcode upstream-side;
 * an HLS plan is phase 2's player surface). The browser never touches
 * upstream profile vocabulary (§5.7 — the server builds the profile). */
export function playerCapabilities(startTicks: number, maxWidth: number, maxHeight: number, maxBitrate: number): {
  containers: string[];
  videoCodecs: string[];
  audioCodecs: string[];
  hls: boolean;
  subtitleFormats: string[];
  maxWidth: number;
  maxHeight: number;
  maxBitrate: number;
  maxAudioChannels: number;
  startTimeTicks: number;
} {
  return {
    containers: ["mp4", "webm"],
    videoCodecs: ["h264", "vp9", "av01"],
    audioCodecs: ["aac", "opus", "mp3", "flac"],
    hls: false,
    subtitleFormats: [],
    maxWidth,
    maxHeight,
    maxBitrate,
    maxAudioChannels: 2,
    startTimeTicks: startTicks,
  };
}

export function renderPlayerView(
  ctx: MediaViewContext,
  itemId: string,
  startTicks: number,
  selection: PlayerSelection = {},
  upNext: PlayerUpNextOptions = {},
): PlayerViewHandle {
  const { winId, content } = ctx;

  const headRow = el("div", { class: "media-player-head" });
  const head = el("h1", {
    class: "media-view-head",
    "data-testid": `media-player-title-${winId}`,
  }, "");

  const settingsBtn = el("button", {
    type: "button",
    class: "media-btn media-player-settings-btn",
    "data-testid": `media-player-settings-${winId}`,
    "data-i18n": "media.player.settings",
    "aria-haspopup": "true",
  }, t("media.player.settings"));
  headRow.append(head, settingsBtn);

  const loading = el("p", {
    class: "media-status",
    "data-testid": `media-player-loading-${winId}`,
    "data-i18n": "media.player.preparing",
    hidden: "true",
  }, t("media.player.preparing"));
  // The failure slot keeps the hidden contract; its face is either the
  // layered naslo-refusal box (plain refusals — the verbatim alert line
  // keeps the media-player-error testid) or the nine-state media-error
  // paragraph (errorStates.ts) — media.css dresses both. The media
  // ELEMENT error face is created on demand into this slot (onError):
  // it is the element's own surface, not a wire refusal.
  const errorSlot = el("div", {
    class: "media-error-slot",
    hidden: "true",
  });

  const video = el("video", {
    class: "media-player-video",
    "data-testid": `media-player-video-${winId}`,
    controls: "true",
    autoplay: "true",
    playsinline: "true",
  }) as HTMLVideoElement;

  const settingsPanel = el("div", {
    class: "media-player-panel",
    "data-testid": `media-player-panel-${winId}`,
    hidden: "true",
  });
  settingsPanel.append(
    el("h2", { class: "media-row-head", "data-i18n": "media.player.quality" }, t("media.player.quality")),
  );
  const qualitySelect = el("select", {
    class: "media-select",
    "data-testid": `media-player-quality-${winId}`,
    "aria-label": t("media.player.quality"),
  }) as HTMLSelectElement;
  for (const opt of QUALITY_OPTIONS) {
    qualitySelect.append(el("option", { value: String(opt.bitrate), "data-i18n": opt.key }, t(opt.key)));
  }
  qualitySelect.value = "0";
  settingsPanel.append(qualitySelect);

  settingsPanel.append(
    el("h2", { class: "media-row-head", "data-i18n": "media.player.speed" }, t("media.player.speed")),
  );
  const speedSelect = el("select", {
    class: "media-select",
    "data-testid": `media-player-speed-${winId}`,
    "aria-label": t("media.player.speed"),
  }) as HTMLSelectElement;
  for (const opt of SPEED_OPTIONS) {
    speedSelect.append(el("option", { value: String(opt.rate), "data-i18n": opt.key }, t(opt.key)));
  }
  speedSelect.value = "1";
  settingsPanel.append(speedSelect);

  content.append(headRow, loading, errorSlot, video, settingsPanel);

  let plan: MediaPlaybackPlan | null = null;
  let started = false;
  let torn = false;
  let seq = 0;
  /** The in-flight prepare's abort surface (naslo-6xx.28): a superseded
   * or torn-down prepare is aborted at the transport, not merely dropped
   * by seq — the wire no longer carries a request whose answer is
   * predetermined to be discarded. */
  let prepareAbort: AbortController | null = null;
  const stoppedPlaySessionIds = new Set<string>();
  /** The resume target of the CURRENT session (changes on a quality
   * re-prepare: the new session starts at the element's live position). */
  let sessionStartTicks = startTicks;
  /* Track selection (§5.9 report fields + naslo-w2uw prepare fields).
   * `selected*Index` is the report state — non-null once the wire carried
   * a streams inventory (a report index is never invented for an
   * inventory the server did not project). `prepare*Index` is the
   * PREPARE state — set only by an explicit user pick or the navigation
   * selection, so a default playback keeps the historical prepare body.
   * `sessionMediaSourceId` narrows every prepare of the session to the
   * version picked on the detail face ("" = upstream default order). */
  let selectedAudioIndex: number | null = null;
  let selectedSubtitleIndex: number | null = null;
  let prepareAudioIndex: number | null = selection.audioStreamIndex ?? null;
  let prepareSubtitleIndex: number | null = selection.subtitleStreamIndex ?? null;
  const sessionMediaSourceId = selection.mediaSourceId ?? "";
  let audioSelect: HTMLSelectElement | null = null;
  let subtitleSelect: HTMLSelectElement | null = null;
  /** The pickers' switch-limit note (naslo-6xx.27); lives only when the
   * streams inventory produced pickers. */
  let trackNote: HTMLElement | null = null;
  /* Up next (naslo-6xx.35): the ended item's identity gates the trigger
   * (Episode + seriesId only); the overlay and its timer live only while
   * the countdown runs. */
  let currentItem: MediaItem | null = null;
  let upNextPanel: HTMLElement | null = null;
  let upNextTimer: number | null = null;
  let upNextAbort: AbortController | null = null;

  function currentReport(reportPlan: MediaPlaybackPlan | null = plan) {
    return {
      playSessionId: reportPlan?.playSessionId ?? "",
      positionTicks: Math.round(video.currentTime * 10_000_000),
      isPaused: video.paused,
      volumeLevel: Math.round(video.volume * 100),
      ...(selectedAudioIndex !== null ? { audioStreamIndex: selectedAudioIndex } : {}),
      ...(selectedSubtitleIndex !== null ? { subtitleStreamIndex: selectedSubtitleIndex } : {}),
      playMethod: reportPlan?.method ?? "",
    };
  }

  function showRefusal(err: unknown, retrySession: () => void): void {
    // Nine-state word present → actionable reason + recovery entry in
    // place (naslo-6xx.10); a plain refusal gets the layered errorBox
    // face with its own re-prepare entry (naslo-0wfp) — retry re-prepares
    // the session (a fresh resource ticket). An uncertain prepare keeps
    // its warning without a recovery button because the item GET does not
    // observe the prepare session result. Playback write failures retain
    // their existing error notification alongside the in-place refusal.
    showMediaFailureOrRefusalLayered(err, errorSlot, `media-player-error-${winId}`, `player-${winId}`, {
      retry: retrySession,
      openLibraries: () => ctx.navigate({ kind: "admin" }),
      openSettings: openAdminSurface,
    }, { notifyFailure: true });
    errorSlot.hidden = false;
  }

  async function report(
    event: "start" | "progress" | "stop",
    reportPlan: MediaPlaybackPlan | null = plan,
    opts: { keepalive?: boolean } = {},
  ): Promise<void> {
    if (reportPlan === null) return;
    try {
      const r = currentReport(reportPlan);
      if (event === "start") await startMediaPlayback(itemId, r);
      else if (event === "progress") await reportMediaPlaybackProgress(itemId, r);
      else await stopMediaPlayback(itemId, r, opts);
    } catch {
      // Reporting is best-effort telemetry; a refusal here must never
      // break playback itself. The in-place surface is for playback
      // refusals (prepare/resource), not for a lost progress ping.
    }
  }

  /** Send one stop per prepared session. Mark synchronously before starting
   * the request so pagehide, quality changes, and teardown cannot race into
   * duplicate stop reports. The snapshot keeps a late prepare's session id
   * stable even after `plan` has moved on. Resolves when the report is on
   * its way (the up-next leg awaits it so the next-up observation sees the
   * freshest played state the session allows). */
  function stopPlan(target: MediaPlaybackPlan | null = plan, keepalive = false): Promise<void> {
    if (target === null || stoppedPlaySessionIds.has(target.playSessionId)) return Promise.resolve();
    stoppedPlaySessionIds.add(target.playSessionId);
    return report("stop", target, keepalive ? { keepalive: true } : {});
  }

  /** A track pick IS a §5.9 progress report (the wire's only switch
   * surface). Unlike the cadence pings it is user-authoritative: a
   * refusal surfaces verbatim in place — silently swallowing it would
   * fake a switch that did not land. */
  async function reportTrackSelection(): Promise<void> {
    if (plan === null || !started) return; // rides the next natural report
    try {
      await reportMediaPlaybackProgress(itemId, currentReport());
      errorSlot.hidden = true;
    } catch (err: unknown) {
      showRefusal(err, () => void reportTrackSelection());
    }
  }

  const onLoadedMetadata = (): void => {
    if (sessionStartTicks > 0) {
      try {
        video.currentTime = ticksToSeconds(sessionStartTicks);
      } catch {
        // A stale resume position past the resource's duration is the
        // element's problem: it clamps or errors through its own path.
      }
    }
    if (!started) {
      started = true;
      void report("start");
    }
  };
  const onPlayPause = (): void => void report("progress");
  const onVolume = (): void => void report("progress");
  const onSeeked = (): void => {
    if (started) void report("progress");
  };
  const onPageHide = (): void => {
    void stopPlan(plan, true);
  };
  const onError = (): void => {
    const code = video.error?.code;
    // The element's OWN error face (product data, browser code verbatim) —
    // not a wire refusal, so it keeps its plain in-place paragraph (the
    // same media-player-error testid the refusal legs render under).
    const face = el("p", {
      class: "media-error",
      "data-testid": `media-player-error-${winId}`,
      role: "alert",
    }, `${t("media.player.error")}${code !== undefined ? ` (code ${String(code)})` : ""}`);
    errorSlot.replaceChildren(face);
    errorSlot.hidden = false;
  };

  /* --- up next / auto-play (naslo-6xx.35) --------------------------------
   * Trigger pinned to the element's `ended` event (a NATURAL end only —
   * pause/seek/teardown never fire it) and gated on the ended item being
   * an Episode with a seriesId. A user restart after the end (the `play`
   * event) cancels the overlay. See the header comment for the full
   * ordering and the mis-queue guard. */
  const dismissUpNext = (): void => {
    if (upNextTimer !== null) {
      window.clearInterval(upNextTimer);
      upNextTimer = null;
    }
    upNextPanel?.remove();
    upNextPanel = null;
  };

  const onPlayAfterEnd = (): void => {
    // A user restart (element autoplay-restart or manual play) is the
    // user's answer: the queued overlay dies, nothing auto-advances.
    if (upNextPanel !== null) dismissUpNext();
  };

  const showUpNextOverlay = (next: MediaItem): void => {
    if (torn || upNextPanel !== null) return;
    const remaining = Math.max(1, upNext.nextEpisodeCountdownSeconds ?? NEXT_EPISODE_COUNTDOWN_SECONDS);
    let secondsLeft = remaining;
    const panel = el("div", {
      class: "media-player-panel",
      "data-testid": `media-player-upnext-${winId}`,
    });
    panel.append(
      el("h2", {
        class: "media-row-head",
        "data-testid": `media-player-upnext-title-${winId}`,
        "data-i18n": "media.player.upNext.title",
      }, t("media.player.upNext.title")),
      // The queued item's name is product data, verbatim.
      el("p", {
        class: "media-status",
        "data-testid": `media-player-upnext-name-${winId}`,
      }, next.name),
    );
    const countdown = el("p", {
      class: "media-status",
      "data-testid": `media-player-upnext-countdown-${winId}`,
    });
    const setCountdownText = (): void => {
      countdown.textContent = t("media.player.upNext.playingIn").replace("{seconds}", String(secondsLeft));
    };
    setCountdownText();
    panel.append(countdown);

    const playNow = el("button", {
      type: "button",
      class: "media-btn media-btn-primary",
      "data-testid": `media-player-upnext-play-${winId}`,
      "data-i18n": "media.player.upNext.playNow",
    }, t("media.player.upNext.playNow"));
    playNow.addEventListener("click", () => {
      dismissUpNext();
      ctx.navigate({ kind: "player", itemId: next.id, startTicks: 0 });
    });
    const cancel = el("button", {
      type: "button",
      class: "media-btn",
      "data-testid": `media-player-upnext-cancel-${winId}`,
      "data-i18n": "media.player.upNext.cancel",
    }, t("media.player.upNext.cancel"));
    cancel.addEventListener("click", dismissUpNext);
    const row = el("div", { class: "media-detail-actions" });
    row.append(playNow, cancel);
    panel.append(row);

    upNextPanel = panel;
    content.append(panel);
    upNextTimer = window.setInterval(() => {
      secondsLeft -= 1;
      if (secondsLeft <= 0) {
        dismissUpNext();
        ctx.navigate({ kind: "player", itemId: next.id, startTicks: 0 });
        return;
      }
      setCountdownText();
    }, 1000);
  };

  async function handleNaturalEnd(): Promise<void> {
    const it = currentItem;
    if (it === null || it.type !== "Episode" || it.seriesId === undefined || it.seriesId === "") return;
    // §5.9 ordering: the ended session's stop report precedes the
    // next-up observation, so upstream's played state is as fresh as
    // this session allows when the query lands.
    await stopPlan(plan);
    if (torn) return;
    upNextAbort?.abort();
    const ac = new AbortController();
    upNextAbort = ac;
    let page: MediaItemsPage;
    try {
      page = await fetchMediaNextUp({ seriesId: it.seriesId, limit: 1 }, { signal: ac.signal });
    } catch (err: unknown) {
      // A failed observation renders verbatim in place — never a silent
      // queue and never a fake "nothing next". Same layered wordless leg
      // as the prepare refusal (naslo-0wfp); it surfaces under the
      // player's in-place slot.
      showMediaFailureOrRefusalLayered(err, errorSlot, `media-player-error-${winId}`, `upnext-${winId}`, {
        retry: () => void handleNaturalEnd(),
        openLibraries: () => ctx.navigate({ kind: "admin" }),
        openSettings: openAdminSurface,
      });
      errorSlot.hidden = false;
      return;
    }
    if (torn || upNextPanel !== null) return;
    const next = page.items[0];
    // 误连播守卫: an empty answer — or one naming the SAME episode back
    // (a resumable echo) — never queues.
    if (next === undefined || next.id === "" || next.id === itemId) return;
    showUpNextOverlay(next);
  }

  const onEnded = (): void => {
    if (!torn) void handleNaturalEnd();
  };
  const progressTimer = window.setInterval(() => {
    if (!torn && started) void report("progress");
  }, PROGRESS_INTERVAL_MS);

  video.addEventListener("loadedmetadata", onLoadedMetadata);
  video.addEventListener("play", onPlayPause);
  video.addEventListener("pause", onPlayPause);
  video.addEventListener("volumechange", onVolume);
  video.addEventListener("seeked", onSeeked);
  video.addEventListener("error", onError);
  video.addEventListener("ended", onEnded);
  video.addEventListener("play", onPlayAfterEnd);
  window.addEventListener("pagehide", onPageHide);

  /** Starts (or RE-starts, on a quality switch) the playback session:
   * prepare → src=plan.resourceUrl verbatim. `atTicks` is the session's
   * resume target (current position on a quality switch). */
  async function startSession(atTicks: number, maxBitrate: number): Promise<void> {
    const mySeq = ++seq;
    prepareAbort?.abort(); // a new session supersedes the in-flight prepare (naslo-6xx.28)
    const ac = new AbortController();
    prepareAbort = ac;
    loading.hidden = false;
    errorSlot.hidden = true;
    try {
      // naslo-w2uw: the session's selection rides every prepare — the
      // version picked on the detail face and the track picks (explicit
      // picks only; unset fields stay off the wire, so a default playback
      // keeps the historical prepare body byte-for-byte).
      const caps = {
        ...playerCapabilities(
          atTicks,
          window.innerWidth || 1920,
          window.innerHeight || 1080,
          maxBitrate,
        ),
        ...(sessionMediaSourceId !== "" ? { mediaSourceId: sessionMediaSourceId } : {}),
        ...(prepareAudioIndex !== null ? { audioStreamIndex: prepareAudioIndex } : {}),
        ...(prepareSubtitleIndex !== null ? { subtitleStreamIndex: prepareSubtitleIndex } : {}),
      };
      const p = await prepareMediaPlayback(itemId, caps, { signal: ac.signal });
      if (mySeq !== seq) {
        // A superseded prepare still created an upstream session. It never
        // becomes the visible plan, so close that captured session here.
        // (Reached only when the answer raced in before the abort took
        // effect — an aborted transport never lands here.)
        stopPlan(p);
        return;
      }
      plan = p;
      sessionStartTicks = atTicks;
      started = false; // the new session reports its own start
      // The ticket route rides VERBATIM (§5.8); every request the element
      // makes re-validates the Naslo session server-side (media.go
      // serveResource). Range/206 is the element's native behavior.
      video.setAttribute("src", p.resourceUrl);
      loading.hidden = true;
    } catch (err: unknown) {
      if (mySeq !== seq) return;
      showRefusal(err, () => void startSession(atTicks, maxBitrate));
      loading.hidden = true;
    }
  }

  const qualityChanged = (): void => {
    const bitrate = Number(qualitySelect.value);
    const atTicks = Math.round(video.currentTime * 10_000_000);
    // End the old session BEFORE the new prepare: one play session per
    // plan; the stop report carries the old session's final position.
    stopPlan(plan);
    plan = null;
    started = false;
    void startSession(atTicks, bitrate);
  };
  qualitySelect.addEventListener("change", qualityChanged);

  speedSelect.addEventListener("change", () => {
    const rate = Number(speedSelect.value);
    if (Number.isFinite(rate) && rate > 0) video.playbackRate = rate;
  });

  settingsBtn.addEventListener("click", () => {
    settingsPanel.hidden = !settingsPanel.hidden;
  });

  /** Builds the audio/subtitle pickers from the item detail's streams
   * projection (phase-2 wire; absent inventory → no pickers). Default
   * selection = the upstream IsDefault audio stream; subtitles start
   * Off (-1) — the element plays none until one is delivered. A pick
   * updates the §5.9 report state AND the prepare state (naslo-w2uw:
   * the picked indices ride the next prepare — the quality rebuild at
   * the current position, upstream changeStream parity). */
  function buildTrackPickers(streams: MediaStream[]): void {
    const audio = streams.filter((s) => s.type === "Audio");
    const subtitles = streams.filter((s) => s.type === "Subtitle");

    if (audio.length === 0 && subtitles.length === 0) return;

    // The honest switch limit rides WITH the pickers: a pick does not
    // hot-swap the current stream (its §5.9 report is the current
    // session's record); it lands on the next prepare, which carries the
    // picked indices (the quality-changed rebuild, or the next playback).
    const note = el("p", {
      class: "media-status",
      "data-testid": `media-player-track-note-${winId}`,
    }, t("media.player.tracks.deferredNote"));
    trackNote = note;

    if (audio.length > 0) {
      settingsPanel.append(
        el("h2", { class: "media-row-head", "data-i18n": "media.player.tracks.audio" }, t("media.player.tracks.audio")),
      );
      const select = el("select", {
        class: "media-select",
        "data-testid": `media-player-audio-${winId}`,
        "aria-label": t("media.player.tracks.audio"),
      }) as HTMLSelectElement;
      for (const s of audio) {
        select.append(el("option", { value: String(s.index) }, streamLabel(s)));
      }
      const def = audio.find((s) => s.isDefault) ?? audio[0];
      if (def !== undefined) {
        selectedAudioIndex = def.index;
        select.value = String(def.index);
      }
      select.addEventListener("change", () => {
        const idx = Number(select.value);
        if (!Number.isInteger(idx)) return;
        selectedAudioIndex = idx;
        prepareAudioIndex = idx; // naslo-w2uw: rides the next prepare
        void reportTrackSelection();
      });
      audioSelect = select;
      settingsPanel.append(select);
    }

    if (subtitles.length > 0) {
      settingsPanel.append(
        el("h2", { class: "media-row-head", "data-i18n": "media.player.tracks.subtitle" }, t("media.player.tracks.subtitle")),
      );
      const select = el("select", {
        class: "media-select",
        "data-testid": `media-player-subtitle-${winId}`,
        "aria-label": t("media.player.tracks.subtitle"),
      }) as HTMLSelectElement;
      select.append(el("option", {
        value: String(SUBTITLE_OFF),
        "data-i18n": "media.player.tracks.off",
      }, t("media.player.tracks.off")));
      for (const s of subtitles) {
        select.append(el("option", { value: String(s.index) }, streamLabel(s)));
      }
      select.value = String(SUBTITLE_OFF);
      selectedSubtitleIndex = SUBTITLE_OFF;
      select.addEventListener("change", () => {
        const idx = Number(select.value);
        if (!Number.isInteger(idx)) return;
        selectedSubtitleIndex = idx;
        prepareSubtitleIndex = idx; // naslo-w2uw: rides the next prepare
        void reportTrackSelection();
      });
      subtitleSelect = select;
      settingsPanel.append(select);
    }

    settingsPanel.append(note);
  }

  async function load(): Promise<void> {
    try {
      const item = await fetchMediaItem(itemId);
      currentItem = item; // gates the up-next trigger (Episode + seriesId)
      head.textContent = item.name; // product data, verbatim
      // The streams projection rides ONLY this detail face (media.go
      // MediaItemView doc) — the pickers are built from it when present.
      if ((item.streams ?? []).length > 0) buildTrackPickers(item.streams ?? []);
    } catch (err: unknown) {
      // The name is cosmetic; the prepare below is the authoritative
      // surface — its refusal (or success) is what the user acts on.
      void err;
    }
    await startSession(startTicks, 0);
  }

  const unsubLocale = languageStore.subscribe(() => {
    loading.textContent = t("media.player.preparing");
    settingsBtn.textContent = t("media.player.settings");
    qualitySelect.setAttribute("aria-label", t("media.player.quality"));
    speedSelect.setAttribute("aria-label", t("media.player.speed"));
    for (const opt of QUALITY_OPTIONS) {
      const o = qualitySelect.querySelector<HTMLElement>(`option[value="${String(opt.bitrate)}"]`);
      if (o !== null) o.textContent = t(opt.key);
    }
    for (const opt of SPEED_OPTIONS) {
      const o = speedSelect.querySelector<HTMLElement>(`option[value="${String(opt.rate)}"]`);
      if (o !== null) o.textContent = t(opt.key);
    }
    // Track pickers: the labels are product data (verbatim); only the
    // headings/aria/Off copy localize. The switch-limit note is catalog
    // copy (media.player.tracks.deferredNote, naslo-w2uw).
    if (audioSelect !== null) audioSelect.setAttribute("aria-label", t("media.player.tracks.audio"));
    if (subtitleSelect !== null) subtitleSelect.setAttribute("aria-label", t("media.player.tracks.subtitle"));
    const off = subtitleSelect?.querySelector<HTMLElement>(`option[value="${String(SUBTITLE_OFF)}"]`);
    if (off !== null && off !== undefined) off.textContent = t("media.player.tracks.off");
    if (trackNote !== null) trackNote.textContent = t("media.player.tracks.deferredNote");
  });

  void load();

  return {
    teardown: () => {
      if (torn) return;
      torn = true;
      seq += 1;
      prepareAbort?.abort(); // an in-flight prepare dies with the view (naslo-6xx.28)
      upNextAbort?.abort(); // an in-flight next-up observation dies with the view
      dismissUpNext(); // the countdown never outlives the view
      window.clearInterval(progressTimer);
      video.removeEventListener("loadedmetadata", onLoadedMetadata);
      video.removeEventListener("play", onPlayPause);
      video.removeEventListener("pause", onPlayPause);
      video.removeEventListener("volumechange", onVolume);
      video.removeEventListener("seeked", onSeeked);
      video.removeEventListener("error", onError);
      video.removeEventListener("ended", onEnded);
      video.removeEventListener("play", onPlayAfterEnd);
      window.removeEventListener("pagehide", onPageHide);
      stopPlan(plan);
      video.removeAttribute("src");
      unsubLocale();
    },
  };
}
