import * as assert from "node:assert/strict";
import * as fs from "node:fs";
import * as os from "node:os";
import * as path from "node:path";
import * as vscode from "vscode";
import type { Api } from "../../src/extension";
import type { Report } from "../../src/report";
import { command, extension, project, replace, restore } from "../helpers";

const log = path.join(os.tmpdir(), `distrolab-fake-${process.pid}.log`);
const calls = (): string[][] =>
  fs.existsSync(log) ? fs.readFileSync(log, "utf8").trim().split("\n").map((line) => JSON.parse(line)) : [];
const settings = () => vscode.workspace.getConfiguration("distrolab");
const text = async (uri: vscode.Uri) => (await vscode.workspace.openTextDocument(uri)).getText();

describe("Extension", () => {
  let api: Api;
  let messages: string[];

  before(async () => {
    api = await extension().activate();
    const fake = path.join(extension().extensionPath, "test", "fake", process.platform === "win32" ? "fake.exe" : "fake");
    await settings().update("path", fake, vscode.ConfigurationTarget.Global);
    process.env.FAKE_LOG = log;
  });

  beforeEach(async () => {
    fs.rmSync(log, { force: true });
    delete process.env.FAKE_ENGINE;
    messages = [];
    const note = async (message: string) => {
      messages.push(message);
      return undefined;
    };
    replace(vscode.window, "showErrorMessage", note);
    replace(vscode.window, "showWarningMessage", note);
    await command("_distrolab.clear#sideBar");
  });

  afterEach(restore);

  after(async () => {
    await settings().update("path", undefined, vscode.ConfigurationTarget.Global);
    fs.rmSync(log, { force: true });
  });

  it("runs a file and shows a result for each distribution", async () => {
    const report = await command<Report>("distrolab.run", project("main.c"));
    assert.deepEqual(calls(), [["run", "--format", "json", "./main.c"]]);
    assert.equal(report?.passed, true);
    const nodes = api.results.getChildren();
    assert.deepEqual(
      nodes.map((n) => n.result.distribution),
      report?.results.map((r) => r.distribution),
    );
    const [first] = api.results.getChildren(nodes[0]).slice(-1);
    assert.equal(first.kind, "output");
    if (first.kind === "output") {
      assert.match(await text(first.uri), /^\$ \/out\/main\nglibc\ndone\nexit status 0\n$/);
    }
  });

  it("uses the open file when it is called from the Command Palette", async () => {
    await vscode.window.showTextDocument(project("main.c"));
    await command("distrolab.run");
    assert.deepEqual(calls(), [["run", "--format", "json", "./main.c"]]);
  });

  it("puts a compiler error in the Problems panel under its distribution", async () => {
    await command("distrolab.run", project("broken.c"));
    const [problem, ...rest] = vscode.languages.getDiagnostics(project("broken.c"));
    assert.equal(rest.length, 0);
    assert.equal(problem.source, "DistroLab");
    assert.equal(problem.severity, vscode.DiagnosticSeverity.Error);
    assert.deepEqual([problem.range.start.line, problem.range.start.character], [1, 9]);
    assert.match(problem.message, /^execinfo\.h: No such file or directory.* \(alpine\)$/);
    assert.match(messages.join(), /^broken\.c failed on alpine\.$/);

    await command("distrolab.run", project("main.c"));
    assert.deepEqual(vscode.languages.getDiagnostics(project("broken.c")), [], "old problems stay");
  });

  for (const [file, line, column] of [
    ["broken.rs", 2, 19],
    ["broken.go", 3, 1],
  ] as const) {
    it(`understands the compiler of ${file}`, async () => {
      const report = await command<Report>("distrolab.run", project(file));
      const errors = vscode.languages
        .getDiagnostics(project(file))
        .filter((d) => d.severity === vscode.DiagnosticSeverity.Error && d.source === "DistroLab");
      assert.ok(errors.length > 0);
      for (const error of errors) {
        assert.deepEqual([error.range.start.line, error.range.start.character], [line, column]);
      }
      const failed = report?.results.filter((r) => r.status === "fail").map((r) => r.distribution) ?? [];
      assert.ok(failed.length > 0);
      for (const name of failed) {
        assert.ok(errors.some((e) => e.message.includes(name)), `${name} is missing`);
      }
    });
  }

  it("shows how a program crashed", async () => {
    await command("distrolab.run", project("crash.c"));
    const item = api.results.getTreeItem(api.results.getChildren()[0]);
    assert.match(String(item.description), /SIGABRT/);
    assert.match(messages.join(), /crash\.c failed on ubuntu-24\.04/);
  });

  it("runs and compares the project of a distrolab.toml", async () => {
    await command("distrolab.runProject");
    await command("distrolab.diffProject", project("distrolab.toml"));
    assert.deepEqual(calls(), [
      ["run", "--format", "json"],
      ["diff", "--format", "json"],
    ]);
  });

  it("shows the comparison as a table", async () => {
    await command("distrolab.diff", project("main.c"));
    const page = await text(api.results.comparisonUri());
    assert.match(page, /^# Comparison of \.\/main\.c\n/);
    assert.match(page, /\| c library \| glibc \| .*fedora.* \|\n\|  \| musl \| alpine \|/);
    assert.match(page, /- \*\*c library:\*\* /);
    assert.doesNotMatch(page, /\| exit status \|/);
  });

  it("opens two outputs in the comparison editor", async () => {
    await command("distrolab.run", project("main.c"));
    const [ubuntu] = api.results.getChildren();
    replace(vscode.window, "showQuickPick", async (items: { label: string }[]) => {
      assert.ok(!items.some((i) => i.label === "ubuntu-24.04"), "a result is offered for comparison with itself");
      return items.find((i) => i.label === "alpine");
    });
    await command("_distrolab.compareWith#sideBar", ubuntu);
    const input = vscode.window.tabGroups.activeTabGroup.activeTab?.input;
    assert.ok(input instanceof vscode.TabInputTextDiff);
    assert.equal(await text(input.original), "glibc\ndone\n");
    assert.equal(await text(input.modified), "not glibc\ndone\n");
  });

  it("passes the chosen distributions on", async () => {
    replace(vscode.window, "showQuickPick", async (items: { label: string; picked: boolean }[]) => {
      assert.ok(items.some((i) => i.label === "alpine" && i.picked));
      assert.ok(items.some((i) => i.label === "gentoo" && !i.picked));
      return items.filter((i) => ["alpine", "fedora"].includes(i.label));
    });
    await command("distrolab.runOn", project("main.c"));
    const on = calls()[1];
    assert.deepEqual(on.slice(0, 4), ["run", "--format", "json", "--on"]);
    assert.deepEqual(on[4].split(",").sort(), ["alpine", "fedora"]);
    await settings().update("distributions", ["arch"], vscode.ConfigurationTarget.Global);
    try {
      await command("distrolab.run", project("main.c"));
      assert.deepEqual(calls()[2], ["run", "--format", "json", "--on", "arch", "./main.c"]);
    } finally {
      await settings().update("distributions", undefined, vscode.ConfigurationTarget.Global);
    }
  });

  it("stops the command when the progress notification is cancelled", async () => {
    const source = new vscode.CancellationTokenSource();
    const seen: string[] = [];
    replace(vscode.window, "withProgress", (_: unknown, task: (...args: unknown[]) => Promise<unknown>) =>
      task(
        {
          report: ({ message }: { message: string }) => {
            seen.push(message);
            source.cancel(); // the command is now at work
          },
        },
        source.token,
      ),
    );
    assert.equal(await command("distrolab.run", project("slow.c")), undefined);
    assert.deepEqual(calls().at(-1), ["stopped"], "the command was not left to clean up");
    assert.deepEqual(seen.slice(0, 2), ["alpine: building the c image for amd64, once", "stopping the containers"]);
    assert.deepEqual(messages, []);
    assert.equal(api.results.report, undefined);
  });

  it("refuses a second run at the same time", async () => {
    const source = new vscode.CancellationTokenSource();
    let working: () => void;
    const started = new Promise<void>((resolve) => (working = resolve));
    replace(vscode.window, "withProgress", (_: unknown, task: (...args: unknown[]) => Promise<unknown>) =>
      task({ report: () => working() }, source.token),
    );
    const first = command("distrolab.run", project("slow.c"));
    await started;
    await command("distrolab.run", project("main.c"));
    assert.match(messages.join(), /still in progress/);
    source.cancel();
    await first;
    assert.equal(calls().filter((c) => c[0] === "run").length, 1);
  });

  it("offers to check the setup when no engine responds", async () => {
    process.env.FAKE_ENGINE = "down";
    const buttons: string[] = [];
    replace(vscode.window, "showErrorMessage", async (message: string, ...items: string[]) => {
      messages.push(message);
      buttons.push(...items);
      return undefined;
    });
    await command("distrolab.run", project("main.c"));
    assert.match(messages.join(), /Cannot connect to the Docker daemon/);
    assert.deepEqual(buttons, ["Check Setup"]);
  });

  it("offers the download when the command is missing", async () => {
    const buttons: string[] = [];
    replace(vscode.window, "showWarningMessage", async (message: string, ...items: string[]) => {
      messages.push(message);
      buttons.push(...items);
      return undefined;
    });
    const fake = settings().get<string>("path");
    const saved = process.env.PATH;
    await settings().update("path", undefined, vscode.ConfigurationTarget.Global);
    process.env.PATH = os.tmpdir();
    try {
      await command("distrolab.run", project("main.c"));
    } finally {
      process.env.PATH = saved;
      await settings().update("path", fake, vscode.ConfigurationTarget.Global);
    }
    assert.match(messages.join(), /was not found/);
    assert.match(buttons.join(), /^Download \d+\.\d+\.\d+,How to Install$/);
    assert.deepEqual(calls(), []);
  });
});
