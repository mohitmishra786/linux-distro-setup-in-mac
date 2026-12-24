import * as path from "node:path";
import * as vscode from "vscode";
import { find, isFile, run, searchPath, type Outcome } from "./command";
import { download, type Release } from "./download";
import { showProblems } from "./problems";
import release from "./release.json";
import { parse, type Distribution, type Report, type Result } from "./report";
import { Results, scheme, type Node } from "./results";

const releases = "https://github.com/mohitmishra786/distrolab/releases/download";
const instructions = "https://github.com/mohitmishra786/distrolab#the-distrolab-command";

/** Returned from activate for the tests. */
export interface Api {
  results: Results;
}

export function activate(context: vscode.ExtensionContext): Api {
  const results = new Results();
  const problems = vscode.languages.createDiagnosticCollection("distrolab");
  const output = vscode.window.createOutputChannel("DistroLab");
  const view = vscode.window.createTreeView<Node>("distrolab.results", { treeDataProvider: results });
  const app = new App(context, results, problems, output, view);

  const commands: Record<string, (...args: never[]) => Promise<unknown>> = {
    "distrolab.run": (uri?: vscode.Uri) => app.file("run", uri),
    "distrolab.runOn": (uri?: vscode.Uri) => app.runOn(uri),
    "distrolab.diff": (uri?: vscode.Uri) => app.file("diff", uri),
    "distrolab.runProject": (uri?: vscode.Uri) => app.project("run", uri),
    "distrolab.diffProject": (uri?: vscode.Uri) => app.project("diff", uri),
    "distrolab.compareOutputs": () => app.compare(),
    "distrolab.doctor": () => app.doctor(),
    "distrolab.download": () => app.download(),
    "_distrolab.compareWith#sideBar": (node: Node) => app.compare(node.result),
    "_distrolab.clear#sideBar": async () => app.clear(),
  };
  context.subscriptions.push(
    problems,
    output,
    view,
    vscode.workspace.registerTextDocumentContentProvider(scheme, results),
    ...Object.entries(commands).map(([name, handler]) =>
      vscode.commands.registerCommand(name, async (...args: unknown[]) => {
        try {
          return await (handler as (...args: unknown[]) => Promise<unknown>)(...args);
        } catch (error) {
          // Not awaited, or the command would last until the message is closed.
          void app.report(error);
          return undefined;
        }
      }),
    ),
  );
  return { results };
}

/** An error that the setup check can explain. */
class EngineError extends Error {}

class App {
  private busy = false;

  constructor(
    private readonly context: vscode.ExtensionContext,
    private readonly results: Results,
    private readonly problems: vscode.DiagnosticCollection,
    private readonly output: vscode.OutputChannel,
    private readonly view: vscode.TreeView<Node>,
  ) {}

  async report(error: unknown): Promise<void> {
    const message = error instanceof Error ? error.message : String(error);
    this.output.appendLine(message);
    if (error instanceof EngineError) {
      if ((await vscode.window.showErrorMessage(message, "Check Setup")) === "Check Setup") {
        await vscode.commands.executeCommand("distrolab.doctor");
      }
      return;
    }
    await vscode.window.showErrorMessage(message);
  }

  clear(): void {
    this.results.show(undefined);
    this.problems.clear();
  }

  /** Runs or compares one source file. */
  async file(command: "run" | "diff", uri?: vscode.Uri, on?: string[]): Promise<Report | undefined> {
    const file = uri ?? vscode.window.activeTextEditor?.document.uri;
    if (file?.scheme !== "file") {
      throw new Error("Open a C, C++, Rust or Go file that is saved on disk first.");
    }
    const name = path.basename(file.fsPath);
    // The ./ keeps a name that starts with a dash from looking like an option.
    return this.execute(command, [`./${name}`], path.dirname(file.fsPath), name, file, on);
  }

  /** Runs or compares what a distrolab.toml says. */
  async project(command: "run" | "diff", uri?: vscode.Uri): Promise<Report | undefined> {
    const file = uri ?? (await this.chooseProject());
    if (!file) {
      return undefined;
    }
    const dir = path.dirname(file.fsPath);
    return this.execute(command, [], dir, path.basename(dir), file);
  }

  private async chooseProject(): Promise<vscode.Uri | undefined> {
    const files = await vscode.workspace.findFiles("**/distrolab.toml", "**/{node_modules,target,.git}/**", 100);
    if (files.length === 0) {
      throw new Error("There is no distrolab.toml in this workspace.");
    }
    if (files.length === 1) {
      return files[0];
    }
    const picked = await vscode.window.showQuickPick(
      files.map((uri) => ({ label: vscode.workspace.asRelativePath(uri), uri })).sort((a, b) => a.label.localeCompare(b.label)),
      { title: "DistroLab: Project" },
    );
    return picked?.uri;
  }

  async runOn(uri?: vscode.Uri): Promise<Report | undefined> {
    const outcome = await this.call(["list", "--format", "json"], undefined, "reading the distributions");
    if (!outcome) {
      return undefined;
    }
    // The list is printed even when no container engine responds.
    const { distributions } = parse<{ schema: number; distributions: Distribution[] }>(outcome.stdout);
    const chosen = this.setting(uri);
    const picked = await vscode.window.showQuickPick(
      distributions.map((d) => ({
        label: d.name,
        description: `${d.title}, ${d.architectures.join(", ")}`,
        picked: chosen.length > 0 ? chosen.includes(d.name) : d.default,
      })),
      { title: "DistroLab: Distributions", canPickMany: true },
    );
    return picked?.length ? this.file("run", uri, picked.map((p) => p.label)) : undefined;
  }

  private setting(scope?: vscode.Uri): string[] {
    return vscode.workspace.getConfiguration("distrolab", scope).get<string[]>("distributions", []);
  }

  private async execute(
    command: "run" | "diff",
    files: string[],
    cwd: string,
    label: string,
    scope: vscode.Uri,
    on = this.setting(scope),
  ): Promise<Report | undefined> {
    if (this.busy) {
      throw new Error("A DistroLab run is still in progress. Cancel it or wait for it to finish.");
    }
    this.busy = true;
    try {
      await vscode.workspace.saveAll(false);
      const args = [command, "--format", "json", ...(on.length > 0 ? ["--on", on.join(",")] : []), ...files];
      const outcome = await this.call(args, cwd, `${command === "run" ? "running" : "comparing"} ${label}`);
      if (!outcome) {
        return undefined;
      }
      if (!outcome.stdout) {
        throw failure(outcome);
      }
      const report = parse<Report>(outcome.stdout);
      this.results.show(report);
      showProblems(this.problems, report);
      await this.present(command, report, label);
      return report;
    } finally {
      this.busy = false;
    }
  }

  private async present(command: "run" | "diff", report: Report, label: string): Promise<void> {
    const failed = report.results.filter((r) => r.status !== "pass" && r.status !== "not available");
    const missing = report.results.filter((r) => r.status === "not available");
    const skipped = missing.length > 0 ? ` Not available: ${missing.map((r) => r.distribution).join(", ")}.` : "";
    if (failed.length > 0) {
      void vscode.window.showWarningMessage(
        `${label} failed on ${failed.map((r) => r.distribution).join(", ")}.${skipped}`,
      );
    } else if (!report.passed) {
      void vscode.window.showWarningMessage(`${label} could not be tested.${skipped}`);
    } else {
      vscode.window.setStatusBarMessage(`$(pass) DistroLab: ${label} passed.${skipped}`, 10_000);
    }
    const [first] = this.results.getChildren();
    if (first) {
      // Opens the view and leaves the cursor in the editor.
      this.view.reveal(first, { select: false, focus: false }).then(undefined, () => undefined);
    }
    if (command === "diff" && report.properties) {
      await vscode.commands.executeCommand("markdown.showPreview", this.results.comparisonUri());
    }
  }

  /** Opens what the program printed on two distributions side by side. */
  async compare(left?: Result): Promise<void> {
    const candidates = this.results.comparable();
    if (candidates.length < 2) {
      throw new Error("Run a program on at least two distributions first.");
    }
    const pick = async (title: string, from: Result[]) =>
      (
        await vscode.window.showQuickPick(
          from.map((result) => ({ label: result.distribution, description: result.reason || result.status, result })),
          { title },
        )
      )?.result;
    const a = left ?? (await pick("DistroLab: First Output", candidates));
    if (!a) {
      return;
    }
    const b = await pick(`DistroLab: Compare ${a.distribution} with`, candidates.filter((r) => r !== a));
    if (b) {
      await vscode.commands.executeCommand(
        "vscode.diff",
        this.results.outputUri(a),
        this.results.outputUri(b),
        `${a.distribution} ↔ ${b.distribution}`,
      );
    }
  }

  async doctor(): Promise<void> {
    const outcome = await this.call(["doctor"], vscode.workspace.workspaceFolders?.[0]?.uri.fsPath, "checking the setup");
    if (outcome) {
      this.output.appendLine(outcome.stdout);
      this.output.show(true);
    }
  }

  /**
   * Calls the command and shows its progress. Returns undefined when the user
   * cancelled, after the containers are gone.
   */
  private async call(args: string[], cwd: string | undefined, title: string): Promise<Outcome | undefined> {
    // VS Code does not start the extension in an untrusted workspace. This is
    // here in case that ever changes.
    if (!vscode.workspace.isTrusted) {
      throw new Error("DistroLab builds and runs the code in the workspace, so it works only in a trusted one.");
    }
    const file = await this.command();
    if (!file) {
      return undefined;
    }
    this.output.appendLine(`> distrolab ${args.join(" ")}`);
    const outcome = await vscode.window.withProgress(
      { location: vscode.ProgressLocation.Notification, title: `DistroLab: ${title}`, cancellable: true },
      async (progress, token) => {
        const ended = await run(
          file,
          args,
          cwd,
          (line) => {
            this.output.appendLine(line);
            progress.report({ message: line });
          },
          (stop) =>
            token.onCancellationRequested(() => {
              progress.report({ message: "stopping the containers" });
              stop();
            }),
        );
        return token.isCancellationRequested ? undefined : ended;
      },
    );
    if (outcome?.status === 3 && args[0] !== "list") {
      throw new EngineError(failure(outcome).message);
    }
    return outcome;
  }

  private get downloads(): string {
    return path.join(this.context.globalStorageUri.fsPath, `distrolab-${release.version}`);
  }

  /** Finds the command, or offers to download it. */
  private async command(): Promise<string | undefined> {
    const configured = vscode.workspace.getConfiguration("distrolab").get<string>("path", "");
    if (configured) {
      if (!(await isFile(configured))) {
        throw new Error(`The setting distrolab.path names ${configured}, which is not a file.`);
      }
      return configured;
    }
    const found = await find(searchPath(), this.downloads);
    if (found) {
      return found;
    }
    const get = `Download ${release.version}`;
    const answer = await vscode.window.showWarningMessage(
      "The distrolab command was not found. DistroLab can download it from its GitHub releases and check it.",
      get,
      "How to Install",
    );
    if (answer === get) {
      await this.download();
      return find([], this.downloads);
    }
    if (answer) {
      await vscode.env.openExternal(vscode.Uri.parse(instructions));
    }
    return undefined;
  }

  async download(): Promise<void> {
    const wanted: Release = { ...release, url: `${releases}/v${release.version}` };
    await vscode.window.withProgress(
      { location: vscode.ProgressLocation.Notification, title: `Downloading distrolab ${wanted.version}`, cancellable: true },
      async (_, token) => {
        const abort = new AbortController();
        token.onCancellationRequested(() => abort.abort());
        await download(wanted, this.downloads, abort.signal);
      },
    );
    this.output.appendLine(`Downloaded distrolab ${wanted.version} to ${this.downloads}.`);
  }
}

/** Turns what the command wrote about a failure into one message. */
function failure(outcome: Outcome): Error {
  const lines = outcome.stderr.split("\n").filter((l) => l.startsWith("distrolab: "));
  const last = lines.at(-1)?.slice("distrolab: ".length);
  return new Error(last ?? `The distrolab command ended with exit status ${outcome.status}.`);
}
