import { describe, expect, it } from "vitest";
import { scaledMediaImageURL } from "./image.ts";

describe("scaledMediaImageURL", () => {
  it("keeps the cache tag and rounds CSS dimensions up after DPR scaling", () => {
    expect(scaledMediaImageURL("/api/media/resources/ticket?tag=rev%2F7", 100.5, 50.1, 2))
      .toBe("/api/media/resources/ticket?tag=rev%2F7&fillWidth=201&fillHeight=101&quality=96");
  });

  it("does not create an image URL without a Jellyfin cache tag", () => {
    expect(scaledMediaImageURL("/api/media/resources/ticket", 160, 240, 1)).toBeNull();
    expect(scaledMediaImageURL(undefined, 160, 240, 1)).toBeNull();
  });
});
