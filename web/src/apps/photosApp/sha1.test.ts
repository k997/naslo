/*
 * Streaming SHA-1 pins (naslo-6xx.5.1.1, §6.7: the upload checksum is
 * client-computed SHA-1 hex). Same discipline as api/upload.test.ts:
 *  A. incremental feeding == one-shot digest (boundary lengths around the
 *     64-byte block, several feed sizes), truth = standard SHA-1 of the
 *     deterministic LCG fixtures (computed offline with node:crypto —
 *     jsdom keeps zero node builtins, tsc types only vite/client);
 *  B. known vectors: sha1("") and sha1("abc");
 *  C. sha1Hex's subtle fast path falls to the pure-TS stream in jsdom —
 *     both paths pinned to the same answers by the same fixtures.
 */
import { describe, expect, it } from "vitest";
import { Sha1Stream, sha1Hex } from "./sha1.ts";

/** Deterministic pseudo-random bytes (LCG, same generator as
 * api/upload.test.ts: identical fixtures stay comparable). */
function pseudoRandom(length: number): Uint8Array {
  const out = new Uint8Array(length);
  let state = 0x2545f491;
  for (let i = 0; i < length; i++) {
    state = Math.imul(state, 0x00343fd) + 0x269ec3 >>> 0;
    out[i] = (state >>> 13) & 0xff;
  }
  return out;
}

/** node:crypto truth, computed offline for the LCG fixtures. */
const TRUTH: Record<number, string> = {
  1: "986b212420e3b977068244e6bd916575bb0c15e5",
  55: "e6b9c5ede4af1bc850bad54f4c5882e11af1ea84",
  56: "e90a910755bfa4fc75928caabfe3bf4611052986",
  64: "fd51225b8fa948acf581c22e803cda943c263ae1",
  119: "e2b30f996e75d9f66c0b7e063898d7fc29fbdabb",
  200: "3a8050a568fb44ab68e5c7908c7e1f8fccad6980",
};

describe("Sha1Stream (pure TS, FIPS 180-4)", () => {
  it("matches the node:crypto truth at block-boundary lengths", () => {
    for (const [lenStr, hex] of Object.entries(TRUTH)) {
      const len = Number(lenStr);
      const data = pseudoRandom(len);
      const stream = new Sha1Stream();
      stream.update(data);
      expect(stream.digestHex(), `length ${len}`).toBe(hex);
    }
  });

  it("incremental feeding == one-shot digest across feed sizes", () => {
    const data = pseudoRandom(200);
    const oneShot = (() => {
      const s = new Sha1Stream();
      s.update(data);
      return s.digestHex();
    })();
    for (const feedSize of [1, 7, 63, 64, 65, 200, 1000]) {
      const stream = new Sha1Stream();
      for (let off = 0; off < data.length; off += feedSize) {
        stream.update(data.subarray(off, Math.min(off + feedSize, data.length)));
      }
      expect(stream.digestHex(), `feedSize ${feedSize}`).toBe(oneShot);
    }
  });

  it("known vectors: empty input and \"abc\"", () => {
    const empty = new Sha1Stream();
    expect(empty.digestHex()).toBe("da39a3ee5e6b4b0d3255bfef95601890afd80709");
    const abc = new Sha1Stream();
    abc.update(new TextEncoder().encode("abc"));
    expect(abc.digestHex()).toBe("a9993e364706816aba3e25717850c26c9cd0d89d");
  });
});

describe("sha1Hex (subtle fast path, pure-TS fallback)", () => {
  it("matches the stream digest on every fixture (jsdom takes the fallback)", async () => {
    for (const lenStr of Object.keys(TRUTH)) {
      const len = Number(lenStr);
      const data = pseudoRandom(len);
      const stream = new Sha1Stream();
      stream.update(data);
      await expect(sha1Hex(data), `length ${len}`).resolves.toBe(stream.digestHex());
    }
  });

  it("produces the 40-char lowercase SHA-1 hex the wire vocabulary pins", async () => {
    const hex = await sha1Hex(new Uint8Array(0));
    expect(hex).toMatch(/^[0-9a-f]{40}$/);
  });
});
