import { defineConfig } from "vitest/config";
import type { Reporter } from "vitest/reporters";
import { mkdirSync, writeFileSync } from "node:fs";

const reportBase = `test-artifacts/vitest-${Date.now()}-${process.pid}`;
// Vitest 3's JSON reporter ignores onFinished's unhandled errors. Preserve
// those separately: the original incident included two such errors.
const errorReporter: Reporter = {
  onFinished(_files, errors = []) {
    mkdirSync("test-artifacts", { recursive: true });
    writeFileSync(`${reportBase}-errors.json`, JSON.stringify(errors, null, 2));
  },
};

export default defineConfig({
  test: {
    environment: "jsdom",
    include: ["src/**/*.test.ts"],
    // Keep each run's identities and errors, including repeated local runs.
    // A summary alone cannot diagnose intermittent worker failures.
    reporters: ["default", "json", errorReporter],
    outputFile: { json: `${reportBase}.json` },
  },
});
