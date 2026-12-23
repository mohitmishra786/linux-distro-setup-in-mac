import * as vscode from "vscode";
import { comparison, programText, stepText, type Report, type Result, type Status } from "./report";

export const scheme = "distrolab";

const icons: Record<Status, [icon: string, color: string]> = {
  pass: ["pass", "testing.iconPassed"],
  fail: ["error", "testing.iconFailed"],
  timeout: ["watch", "testing.iconFailed"],
  "not available": ["circle-slash", "testing.iconSkipped"],
  error: ["warning", "testing.iconErrored"],
};

export interface OutputNode {
  kind: "output";
  result: Result;
  label: string;
  uri: vscode.Uri;
}

export type Node = { kind: "distribution"; result: Result } | OutputNode;

/** Holds the last report. It fills the tree and the read-only documents. */
export class Results implements vscode.TreeDataProvider<Node>, vscode.TextDocumentContentProvider {
  private readonly changed = new vscode.EventEmitter<Node | undefined>();
  readonly onDidChangeTreeData = this.changed.event;
  private readonly documents = new Map<string, string>();
  private nodes: Node[] = [];
  private count = 0;
  report: Report | undefined;

  show(report: Report | undefined): void {
    this.report = report;
    this.documents.clear();
    // The number keeps the documents of two runs apart in the editor.
    this.count++;
    this.nodes = (report?.results ?? []).map((result) => ({ kind: "distribution", result }));
    for (const result of report?.results ?? []) {
      if (result.build) {
        this.documents.set(this.uri(result, "build.txt").path, stepText(result.build));
      }
      if (result.run) {
        this.documents.set(this.uri(result, "program.txt").path, stepText(result.run));
        this.documents.set(this.outputUri(result).path, programText(result.run));
      }
    }
    if (report?.properties) {
      this.documents.set(this.comparisonUri().path, comparison(report));
    }
    void vscode.commands.executeCommand("setContext", "distrolab.hasResults", report !== undefined);
    this.changed.fire(undefined);
  }

  private uri(result: Result, name: string): vscode.Uri {
    return vscode.Uri.from({ scheme, path: `/${this.count}/${result.distribution}/${name}` });
  }

  /** What the program printed and nothing else. */
  outputUri(result: Result): vscode.Uri {
    return this.uri(result, "output.txt");
  }

  comparisonUri(): vscode.Uri {
    return vscode.Uri.from({ scheme, path: `/${this.count}/comparison.md` });
  }

  /** The results that have program output to compare. */
  comparable(): Result[] {
    return (this.report?.results ?? []).filter((r) => r.run);
  }

  provideTextDocumentContent(uri: vscode.Uri): string {
    return this.documents.get(uri.path) ?? "This result was replaced by a newer run.\n";
  }

  getChildren(node?: Node): Node[] {
    if (!node) {
      return this.nodes;
    }
    if (node.kind !== "distribution") {
      return [];
    }
    const { result } = node;
    const children: Node[] = [];
    if (result.build) {
      children.push({ kind: "output", result, label: "Build output", uri: this.uri(result, "build.txt") });
    }
    if (result.run) {
      children.push({ kind: "output", result, label: "Program output", uri: this.uri(result, "program.txt") });
    }
    return children;
  }

  getParent(node: Node): Node | undefined {
    return node.kind === "output" ? this.nodes.find((n) => n.result === node.result) : undefined;
  }

  getTreeItem(node: Node): vscode.TreeItem {
    if (node.kind === "output") {
      const item = new vscode.TreeItem(node.label);
      item.iconPath = new vscode.ThemeIcon("output");
      item.command = { command: "vscode.open", title: "Open", arguments: [node.uri] };
      return item;
    }
    const { result } = node;
    const open = result.status === "pass" ? vscode.TreeItemCollapsibleState.Collapsed : vscode.TreeItemCollapsibleState.Expanded;
    const item = new vscode.TreeItem(
      result.distribution,
      result.build || result.run ? open : vscode.TreeItemCollapsibleState.None,
    );
    const [icon, color] = icons[result.status];
    item.iconPath = new vscode.ThemeIcon(icon, new vscode.ThemeColor(color));
    item.description = [result.reason || result.status, result.emulated ? `${result.arch}, emulated` : ""]
      .filter(Boolean)
      .join(" · ");
    item.tooltip = [result.title, `${result.arch}${result.emulated ? " (emulated)" : ""}`, result.compiler, result.reason]
      .filter(Boolean)
      .join("\n");
    item.contextValue = result.run ? "distribution" : "distributionWithoutOutput";
    return item;
  }
}
