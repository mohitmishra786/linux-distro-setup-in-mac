import { mkdtempSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { defineConfig } from "@vscode/test-cli";

const real = Boolean(process.env.DISTROLAB_REAL);
// The default directory is inside the repository, and on macOS the path of the
// socket in it is too long.
const profile = mkdtempSync(join(tmpdir(), "dl-"));

export default defineConfig({
  files: real ? "dist-test/real.test.js" : "dist-test/!(real).test.js",
  version: process.env.VSCODE_VERSION ?? "stable",
  workspaceFolder: "test/testdata",
  launchArgs: ["--disable-extensions", "--disable-workspace-trust", `--user-data-dir=${profile}`],
  mocha: { ui: "bdd", timeout: real ? 600_000 : 30_000 },
});
