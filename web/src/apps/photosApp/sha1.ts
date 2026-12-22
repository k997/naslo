/*
 * Streaming SHA-1 (issue naslo-6xx.5.1.1, §6.7: "上传前客户端计算
 * SHA-1" — the checksum rides X-Photos-Checksum and the batch dedup
 * check). Same discipline as api/upload.ts's SHA-256: browsers take the
 * crypto.subtle fast path; environments without WebCrypto (jsdom) fall
 * to the pure-TS FIPS 180-4 implementation — both paths are pinned to
 * the same answers by photosApp/sha1.test.ts.
 *
 * No dependencies, no enums (erasableSyntaxOnly). update() accepts any
 * sizes any number of times; digestHex() terminates (it feeds padding —
 * call it once).
 */

/** FIPS 180-4 SHA-1, streaming. */
export class Sha1Stream {
  private h0 = 0x67452301;
  private h1 = 0xefcdab89;
  private h2 = 0x98badcfe;
  private h3 = 0x10325476;
  private h4 = 0xc3d2e1f0;
  private readonly block = new Uint8Array(64);
  private blockUsed = 0;
  private bytesTotal = 0;

  update(data: Uint8Array): void {
    this.bytesTotal += data.length;
    let i = 0;
    if (this.blockUsed > 0) {
      const take = Math.min(64 - this.blockUsed, data.length);
      this.block.set(data.subarray(0, take), this.blockUsed);
      this.blockUsed += take;
      i = take;
      if (this.blockUsed === 64) {
        this.transform(this.block);
        this.blockUsed = 0;
      }
    }
    while (i + 64 <= data.length) {
      this.transform(data.subarray(i, i + 64));
      i += 64;
    }
    if (i < data.length) {
      this.block.set(data.subarray(i), 0);
      this.blockUsed = data.length - i;
    }
  }

  digestHex(): string {
    // Terminator block: 0x80 + zero pad + 64-bit big-endian bit length
    // (FIPS 180-4 §5.1.1). SHA-1 lengths below 2^53 bytes make the hi
    // word 0 by construction; the arithmetic still carries it honestly.
    const totalBits = this.bytesTotal * 8;
    const hi = Math.floor(totalBits / 4294967296);
    const lo = totalBits >>> 0;
    const padLen = this.blockUsed + 9 <= 64 ? 64 - this.blockUsed : 128 - this.blockUsed;
    const pad = new Uint8Array(padLen);
    pad[0] = 0x80;
    const dv = new DataView(pad.buffer);
    dv.setUint32(padLen - 8, hi);
    dv.setUint32(padLen - 4, lo);
    this.update(pad);

    const words = [this.h0, this.h1, this.h2, this.h3, this.h4];
    const out = new Uint8Array(20);
    const odv = new DataView(out.buffer);
    for (let i = 0; i < 5; i++) odv.setUint32(i * 4, words[i] as number);
    return bytesToHex(out);
  }

  private transform(block: Uint8Array): void {
    const w = new Uint32Array(80);
    const dv = new DataView(block.buffer, block.byteOffset, block.byteLength);
    for (let i = 0; i < 16; i++) w[i] = dv.getUint32(i * 4);
    // Message schedule (FIPS 180-4 §6.1.1): Wt = ROTL1(Wt-3 ^ Wt-8 ^
    // Wt-14 ^ Wt-16).
    for (let i = 16; i < 80; i++) {
      const x = (w[i - 3] as number) ^ (w[i - 8] as number) ^ (w[i - 14] as number) ^ (w[i - 16] as number);
      w[i] = rotl(x, 1);
    }
    let a = this.h0;
    let b = this.h1;
    let c = this.h2;
    let d = this.h3;
    let e = this.h4;
    for (let i = 0; i < 80; i++) {
      let f: number;
      let k: number;
      if (i < 20) {
        f = ((b & c) | (~b & d)) >>> 0;
        k = 0x5a827999;
      } else if (i < 40) {
        f = (b ^ c ^ d) >>> 0;
        k = 0x6ed9eba1;
      } else if (i < 60) {
        f = ((b & c) | (b & d) | (c & d)) >>> 0;
        k = 0x8f1bbcdc;
      } else {
        f = (b ^ c ^ d) >>> 0;
        k = 0xca62c1d6;
      }
      const temp = (rotl(a, 5) + f + e + k + (w[i] as number)) >>> 0;
      e = d;
      d = c;
      c = rotl(b, 30);
      b = a;
      a = temp;
    }
    this.h0 = (this.h0 + a) >>> 0;
    this.h1 = (this.h1 + b) >>> 0;
    this.h2 = (this.h2 + c) >>> 0;
    this.h3 = (this.h3 + d) >>> 0;
    this.h4 = (this.h4 + e) >>> 0;
  }
}

function rotl(x: number, n: number): number {
  return ((x << n) | (x >>> (32 - n))) >>> 0;
}

function bytesToHex(b: Uint8Array): string {
  let out = "";
  for (const byte of b) out += byte.toString(16).padStart(2, "0");
  return out;
}

/** One-shot SHA-1 hex: crypto.subtle when present (browsers), the pure-TS
 * implementation otherwise (jsdom) — identical answers, one test family. */
export async function sha1Hex(data: Uint8Array): Promise<string> {
  const subtle = globalThis.crypto?.subtle;
  if (subtle !== undefined) {
    // Copy into a fresh ArrayBuffer-backed view: BufferSource requires
    // ArrayBuffer (TS 5.7 generic typed arrays); the copy is one-pass.
    const buf = await subtle.digest("SHA-1", new Uint8Array(data));
    return bytesToHex(new Uint8Array(buf));
  }
  const stream = new Sha1Stream();
  stream.update(data);
  return stream.digestHex();
}
