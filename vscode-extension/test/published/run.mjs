// Installs the extension from the Marketplace into a new VS Code and starts
// index.js in it. The install workflow runs this.
import { mkdirSync, mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { runTests, runVSCodeCommand } from "@vscode/test-electron";

const here = fileURLToPath(new URL(".", import.meta.url));
const tmp = mkdtempSync(join(tmpdir(), "dl-"));
const workspace = join(tmp, "project");
mkdirSync(workspace);
writeFileSync(join(workspace, "hello.c"), '#include <stdio.h>\nint main(void) { puts("hello"); }\n');

const profile = [`--user-data-dir=${join(tmp, "user")}`, `--extensions-dir=${join(tmp, "extensions")}`];
const { stdout } = await runVSCodeCommand(["--install-extension", "mohitmishra.distrolab", ...profile]);
console.log(stdout);
await runTests({
  extensionDevelopmentPath: here,
  extensionTestsPath: join(here, "index.js"),
  extensionTestsEnv: { STORAGE: join(tmp, "user", "User", "globalStorage", "mohitmishra.distrolab") },
  launchArgs: [workspace, "--disable-workspace-trust", ...profile],
});
