/*
 * Open-with registry tests (naslo-ajyh): the plan matrix (extension ×
 * size × capability), the office-missing fallbacks, and the budget
 * refusals. Pure functions — no mocks.
 */
import { describe, expect, it } from "vitest";
import {
  AUDIO_INLINE_MAX_BYTES,
  EDIT_MAX_BYTES,
  PDF_INLINE_MAX_BYTES,
  DOCX_INLINE_MAX_BYTES,
  extensionOf,
  planOpen,
} from "./openwith.ts";
import type { PreviewCapabilities } from "../../api/files.ts";

const caps: PreviewCapabilities = {
  preview: { image: true, text: true, video: true },
  thumbnail: { image: true },
  limits: { maxPreviewBytes: 1 << 20, maxTextSampleBytes: 1 << 20, maxThumbnailSourceBytes: 1 << 20 },
  office: { available: false, formats: [] },
  extract: false,
};

const noCaps = null;

describe("planOpen", () => {
  it("routes images and videos to the quick preview pane only with capability", () => {
    expect(planOpen({ name: "a.png", size: 10 }, caps)).toEqual({ action: "quickPreview" });
    expect(planOpen({ name: "a.mp4", size: 10 }, caps)).toEqual({ action: "quickPreview" });
    // 无能力不显示入口: without the report there is no verdict at all.
    expect(planOpen({ name: "a.png", size: 10 }, noCaps)).toEqual({ action: "download" });
    expect(
      planOpen({ name: "a.png", size: 10 }, { ...caps, preview: { image: false, text: true, video: false } }),
    ).toEqual({ action: "download" });
  });

  it("routes the text family to the document surface with the right viewer", () => {
    expect(planOpen({ name: "notes.txt", size: 10 }, caps)).toEqual({
      action: "document", viewer: "text", editable: true,
    });
    expect(planOpen({ name: "README.md", size: 10 }, caps)).toEqual({
      action: "document", viewer: "markdown", editable: true,
    });
    expect(planOpen({ name: "data.csv", size: 10 }, caps)).toEqual({
      action: "document", viewer: "csv", editable: true,
    });
    expect(planOpen({ name: "data.tsv", size: 10 }, caps)).toEqual({
      action: "document", viewer: "csv", editable: true,
    });
    expect(planOpen({ name: "main.go", size: 10 }, caps)).toEqual({
      action: "document", viewer: "text", editable: true,
    });
  });

  it("routes the engine vocabulary to the ONLYOFFICE leg when connected (naslo-wsgw7)", () => {
    const engineCaps: PreviewCapabilities = {
      ...caps,
      office: {
        available: true,
        formats: ["docx", "doc", "odt", "rtf", "xlsx", "xls", "xlsm", "ods", "pptx", "ppt", "odp"],
      },
    };
    // 完整引擎优先于轻量只读预览:docx/xlsx 从轻量只读升级到引擎。
    expect(planOpen({ name: "a.docx", size: DOCX_INLINE_MAX_BYTES + 1 }, engineCaps)).toEqual({
      action: "document", viewer: "office", editable: true,
    });
    expect(planOpen({ name: "a.xlsx", size: 10 }, engineCaps)).toEqual({
      action: "document", viewer: "office", editable: true,
    });
    // officeMissing 家族(doc/ppt/xls/rtf)从无回退下载升级到引擎。
    expect(planOpen({ name: "a.pptx", size: 10 }, engineCaps)).toEqual({
      action: "document", viewer: "office", editable: true,
    });
    expect(planOpen({ name: "a.rtf", size: 10 }, engineCaps)).toEqual({
      action: "document", viewer: "office", editable: true,
    });
    // 引擎腿没有前端尺寸预算(无内存解码;服务端在会话期自守预算)。
    expect(planOpen({ name: "a.docx", size: 1 << 30 }, engineCaps)).toEqual({
      action: "document", viewer: "office", editable: true,
    });
  });

  it("keeps the lightweight editable family when the engine is connected", () => {
    const engineCaps: PreviewCapabilities = {
      ...caps,
      office: { available: true, formats: ["docx", "xlsx", "pptx"] },
    };
    // 词表由服务端钉死:text/md/csv 不在词表内,轻量可编辑面不被夺走。
    expect(planOpen({ name: "notes.txt", size: 10 }, engineCaps)).toEqual({
      action: "document", viewer: "text", editable: true,
    });
    expect(planOpen({ name: "README.md", size: 10 }, engineCaps)).toEqual({
      action: "document", viewer: "markdown", editable: true,
    });
    expect(planOpen({ name: "data.csv", size: 10 }, engineCaps)).toEqual({
      action: "document", viewer: "csv", editable: true,
    });
  });

  it("falls back to the lightweight verdicts when no engine is connected", () => {
    expect(planOpen({ name: "a.docx", size: 10 }, caps)).toEqual({
      action: "document", viewer: "docx", editable: false,
    });
    expect(planOpen({ name: "a.pptx", size: 10 }, caps)).toEqual({ action: "officeMissing", ext: "pptx" });
    expect(planOpen({ name: "a.docx", size: 10 }, { ...caps, office: { available: false, formats: [] } })).toEqual({
      action: "document", viewer: "docx", editable: false,
    });
    // available 但词表不含该扩展(服务端是词表权威)→ 轻量回退。
    expect(planOpen({ name: "a.docx", size: 10 }, { ...caps, office: { available: true, formats: ["xlsx"] } })).toEqual({
      action: "document", viewer: "docx", editable: false,
    });
  });

  it("downloads oversize text instead of pretending the editor can hold it", () => {
    expect(planOpen({ name: "big.log", size: EDIT_MAX_BYTES + 1 }, caps)).toEqual({ action: "download" });
    expect(planOpen({ name: "ok.log", size: EDIT_MAX_BYTES }, caps)).toEqual({
      action: "document", viewer: "text", editable: true,
    });
  });

  it("keeps pdf/docx/xlsx readable and read-only, with size fallbacks", () => {
    expect(planOpen({ name: "a.pdf", size: 10 }, caps)).toEqual({
      action: "document", viewer: "pdf", editable: false,
    });
    expect(planOpen({ name: "a.docx", size: 10 }, caps)).toEqual({
      action: "document", viewer: "docx", editable: false,
    });
    expect(planOpen({ name: "a.xlsx", size: 10 }, caps)).toEqual({
      action: "document", viewer: "xlsx", editable: false,
    });
    expect(planOpen({ name: "a.ods", size: 10 }, caps)).toEqual({
      action: "document", viewer: "xlsx", editable: false,
    });
    expect(planOpen({ name: "huge.pdf", size: PDF_INLINE_MAX_BYTES + 1 }, caps)).toEqual({
      action: "download",
    });
  });

  it("answers officeMissing for office formats with no lightweight fallback", () => {
    for (const ext of ["doc", "ppt", "pptx", "xls", "rtf"]) {
      expect(planOpen({ name: `legacy.${ext}`, size: 10 }, caps)).toEqual({
        action: "officeMissing", ext,
      });
    }
  });

  it("routes audio to the quick pane extension-driven, without any capability flag (naslo-btdnk)", () => {
    // The capability report has no audio axis: the verdict stands with
    // caps in flight AND with every preview flag off (the browser's
    // <audio> decoder is the playback engine; the pane's bytes ride the
    // read face a download uses).
    for (const ext of ["mp3", "m4a", "aac", "flac", "wav", "ogg", "oga", "opus", "weba"]) {
      expect(planOpen({ name: `track.${ext}`, size: 10 }, caps)).toEqual({ action: "quickPreview" });
      expect(planOpen({ name: `track.${ext}`, size: 10 }, noCaps)).toEqual({ action: "quickPreview" });
      expect(
        planOpen({ name: `track.${ext}`, size: 10 }, { ...caps, preview: { image: false, text: false, video: false } }),
      ).toEqual({ action: "quickPreview" });
    }
    // The engine leg never sees audio vocabulary: a connected engine does
    // not dethrone the audio pane either.
    expect(
      planOpen({ name: "track.mp3", size: 10 }, { ...caps, office: { available: true, formats: ["mp3"] } }),
    ).toEqual({ action: "quickPreview" });
    // Over the front-end inline budget → the honest download fallback
    // (the pane decodes the whole blob; the budget bounds the heap).
    expect(planOpen({ name: "concert.flac", size: AUDIO_INLINE_MAX_BYTES }, caps)).toEqual({ action: "quickPreview" });
    expect(planOpen({ name: "concert.flac", size: AUDIO_INLINE_MAX_BYTES + 1 }, caps)).toEqual({ action: "download" });
  });

  it("downloads unknown types and extension-less names", () => {
    expect(planOpen({ name: "blob.bin", size: 10 }, caps)).toEqual({ action: "download" });
    expect(planOpen({ name: "noext", size: 10 }, caps)).toEqual({ action: "download" });
    expect(planOpen({ name: ".hidden", size: 10 }, caps)).toEqual({ action: "download" });
  });

  it("extensionOf is case-insensitive and ignores dotfiles", () => {
    expect(extensionOf("A.TXT")).toBe("txt");
    expect(extensionOf("archive.tar.gz")).toBe("gz");
    expect(extensionOf("noext")).toBe("");
    expect(extensionOf(".bashrc")).toBe("");
  });
});
