/*
 * previewStage unit pins (naslo-btdnk): the pure zoom/gesture kernel the
 * image stage drives — the double-click cycle, the additive wheel step
 * with clamp, the fork's rubber-band + axis-decision + commit thresholds,
 * and the one-axis drag offset. DOM event wiring is the thin glue around
 * these (covered by the component-level pane tests).
 */
import { describe, expect, it } from "vitest";
import {
  GESTURE_COMMIT_X_PX,
  GESTURE_COMMIT_Y_PX,
  STAGE_ZOOM_MAX,
  STAGE_ZOOM_MIN,
  commitGesture,
  decideGesture,
  gestureOffset,
  rubberband,
  zoomCycle,
  zoomWheel,
} from "./previewStage.ts";

describe("zoomCycle (double-click 1→2→4→1)", () => {
  it("cycles exactly 1 → 2 → 4 → 1", () => {
    expect(zoomCycle(1)).toBe(2);
    expect(zoomCycle(2)).toBe(4);
    expect(zoomCycle(4)).toBe(1);
    expect(zoomCycle(1)).toBe(2);
  });

  it("any in-between scale rounds up to the next level", () => {
    expect(zoomCycle(1.25)).toBe(2);
    expect(zoomCycle(2.5)).toBe(4);
    expect(zoomCycle(3.9)).toBe(4);
  });
});

describe("zoomWheel (additive 0.25 step, clamped [1,4])", () => {
  it("steps in on deltaY < 0 and out on deltaY > 0", () => {
    expect(zoomWheel(1, -1)).toBe(1.25);
    expect(zoomWheel(1.25, -1)).toBe(1.5);
    expect(zoomWheel(1.25, 1)).toBe(1);
  });

  it("clamps at both bounds — never below 1, never above 4", () => {
    expect(zoomWheel(STAGE_ZOOM_MIN, 1)).toBe(1);
    expect(zoomWheel(STAGE_ZOOM_MAX, -1)).toBe(4);
    let s = STAGE_ZOOM_MIN;
    for (let i = 0; i < 40; i++) {
      s = zoomWheel(s, -1);
      expect(s).toBeLessThanOrEqual(STAGE_ZOOM_MAX);
      expect(s).toBeGreaterThanOrEqual(STAGE_ZOOM_MIN);
    }
  });
});

describe("rubberband (fork resistance: 1:1 to the band, 0.32 beyond)", () => {
  it("follows 1:1 inside the band, sign preserved", () => {
    expect(rubberband(0, 100)).toBe(0);
    expect(rubberband(100, 100)).toBe(100);
    expect(rubberband(-100, 100)).toBe(-100);
  });

  it("resists beyond the band at the 0.32 factor", () => {
    expect(rubberband(200, 100)).toBeCloseTo(100 + 100 * 0.32, 10);
    expect(rubberband(-150, 100)).toBeCloseTo(-(100 + 50 * 0.32), 10);
  });
});

describe("decideGesture (one-time axis, fork ratios)", () => {
  it("stays undecided below 12px on both axes", () => {
    expect(decideGesture(0, 0)).toBeNull();
    expect(decideGesture(11, 11)).toBeNull();
    expect(decideGesture(5, -5)).toBeNull();
  });

  it("decides horizontal when |dx| clearly dominates", () => {
    expect(decideGesture(60, 0)).toBe("horizontal");
    expect(decideGesture(-60, 10)).toBe("horizontal");
    // 1.2x still meets the 1.12 ratio — dominance, not a tie.
    expect(decideGesture(60, 50)).toBe("horizontal");
    // 50 vs 45 (~1.11x) stays below the ratio: undecided.
    expect(decideGesture(50, 45)).toBeNull();
  });

  it("decides downward dismiss only for downward dominance (up never dismisses)", () => {
    expect(decideGesture(0, 60)).toBe("vertical-dismiss");
    expect(decideGesture(10, 60)).toBe("vertical-dismiss");
    expect(decideGesture(0, -60)).toBeNull(); // up-drag is nothing
    // 54 vs 50 (~1.08x) stays below the ratio: undecided.
    expect(decideGesture(50, 54)).toBeNull();
  });
});

describe("commitGesture (release-time intents)", () => {
  it("commits prev on a rightward flip past the threshold (content follows the finger)", () => {
    expect(commitGesture(GESTURE_COMMIT_X_PX, 0)).toBe("prev");
    expect(commitGesture(GESTURE_COMMIT_X_PX - 1, 0)).toBeNull();
  });

  it("commits next on a leftward flip past the threshold", () => {
    expect(commitGesture(-GESTURE_COMMIT_X_PX, 0)).toBe("next");
    expect(commitGesture(-(GESTURE_COMMIT_X_PX - 1), 0)).toBeNull();
  });

  it("commits close on a downward drag past the threshold; up never closes", () => {
    expect(commitGesture(0, GESTURE_COMMIT_Y_PX)).toBe("close");
    expect(commitGesture(0, GESTURE_COMMIT_Y_PX - 1)).toBeNull();
    expect(commitGesture(0, -GESTURE_COMMIT_Y_PX)).toBeNull();
  });

  it("an undecided axis commits nothing (snap back)", () => {
    expect(commitGesture(11, 11)).toBeNull();
    expect(commitGesture(30, 30)).toBeNull();
  });
});

describe("gestureOffset (the drag's transform feedback)", () => {
  it("a decided horizontal drag tracks x only, rubber-banded", () => {
    const off = gestureOffset(200, 10);
    expect(off.x).toBeCloseTo(100 + 100 * 0.32, 10);
    expect(off.y).toBe(0);
    expect(gestureOffset(-40, 5).y).toBe(0);
  });

  it("a decided vertical drag tracks downward only (up-drag never drags toward a dismiss)", () => {
    expect(gestureOffset(5, 200).x).toBe(0);
    expect(gestureOffset(5, 200).y).toBeCloseTo(100 + 100 * 0.32, 10);
    // Upward drag: the dismissed direction is unreachable, so y stays 0.
    expect(gestureOffset(5, -200).y).toBe(0);
    expect(gestureOffset(5, -200).x).toBe(0);
  });

  it("an undecided short jitter follows the pointer; undecided long input damps to the likely axis", () => {
    expect(gestureOffset(3, 4)).toEqual({ x: 3, y: 4 });
    expect(gestureOffset(300, 10).y).toBe(0);
    expect(gestureOffset(10, 300).x).toBe(0);
  });
});
