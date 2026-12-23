import * as assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import * as path from "node:path";
import * as vscode from "vscode";
import type { Api } from "../../src/extension";
import type { Report } from "../../src/report";
import { command, extension, project, replace, restore } from "../helpers";

// Runs with DISTROLAB_REAL=path/to/distrolab and needs Docker. With
// SCREENSHOTS=directory it also takes the pictures of the README, which needs an
// X server and ImageMagick.

const containers = () =>
  execFileSync("docker", ["ps", "--all", "--quiet", "--filter", "label=distrolab=container"], { encoding: "utf8" }).trim();
const settle = (ms = 2500) => new Promise((resolve) => setTimeout(resolve, ms));

async function screenshot(name: string): Promise<void> {
  if (process.env.SCREENSHOTS) {
    await settle();
    execFileSync("import", ["-window", "root", path.join(process.env.SCREENSHOTS, `${name}.png`)]);
  }
}

describe("With the real command", () => {
  let api: Api;

  before(async () => {
    api = await extension().activate();
    const settings = vscode.workspace.getConfiguration();
    await settings.update("distrolab.path", process.env.DISTROLAB_REAL, vscode.ConfigurationTarget.Global);
    await settings.update("workbench.startupEditor", "none", vscode.ConfigurationTarget.Global);
    await settings.update("window.commandCenter", false, vscode.ConfigurationTarget.Global);
    await command("workbench.action.closeAuxiliaryBar");
    await command("notifications.clearAll");
  });

  afterEach(restore);

  it("finds the error that only Alpine has", async () => {
    await vscode.window.showTextDocument(project("broken.c"));
    const report = await command<Report>("distrolab.run", project("broken.c"));
    assert.deepEqual(
      report?.results.filter((r) => r.status === "fail").map((r) => r.distribution),
      ["alpine"],
    );
    const [problem] = vscode.languages.getDiagnostics(project("broken.c")).filter((d) => d.source === "DistroLab");
    assert.match(problem.message, /execinfo\.h.*\(alpine\)/);
    await command("workbench.view.extension.distrolab");
    await command("workbench.actions.view.problems");
    await command("notifications.clearAll");
    await screenshot("problems");
    await command("workbench.action.closePanel");
  });

  it("compares the programs", async () => {
    await command("workbench.action.closeAllEditors");
    const report = await command<Report>("distrolab.diff", project("main.c"));
    assert.ok(report?.properties?.some((p) => p.name === "c library" && p.differs));
    await screenshot("comparison");
  });

  it("compares two outputs", async () => {
    await command("workbench.action.closeAllEditors");
    replace(vscode.window, "showQuickPick", async (items: { label: string }[]) => items.find((i) => i.label === "alpine"));
    await command("_distrolab.compareWith#sideBar", api.results.getChildren()[0]);
    await screenshot("outputs");
  });

  it("leaves no container behind after it was cancelled", async () => {
    const source = new vscode.CancellationTokenSource();
    replace(vscode.window, "withProgress", (_: unknown, task: (...args: unknown[]) => Promise<unknown>) =>
      task({ report: () => undefined }, source.token),
    );
    const run = command("distrolab.run", project("slow.c"));
    while (!containers()) {
      await settle(200);
    }
    source.cancel();
    assert.equal(await run, undefined);
    assert.equal(containers(), "");
  });
});
