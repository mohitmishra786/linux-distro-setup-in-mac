import * as path from "node:path";
import * as vscode from "vscode";
import type { Report } from "./report";

export interface Problem {
  file: string; // as the compiler wrote it
  line: number; // from 1
  column: number; // from 1
  severity: "error" | "warning";
  message: string;
}

// gcc:  ./main.c:3:12: error: 'x' undeclared
// go:   ./main.go:4:2: undefined: x
const position = /^(.+?):(\d+):(\d+): (?:(fatal error|error|warning|note): )?(.+)$/;
// rustc puts the message first and the place on a line of its own.
const rustMessage = /^(error|warning)(?:\[\w+\])?: (.+)$/;
const rustPlace = /^\s*--> (.+?):(\d+):(\d+)$/;

/** Finds the errors and warnings in what a compiler printed. */
export function parseProblems(output: string): Problem[] {
  const problems: Problem[] = [];
  let rust: { severity: "error" | "warning"; message: string } | undefined;
  for (const line of output.split(/\r?\n/)) {
    const message = rustMessage.exec(line);
    if (message) {
      rust = { severity: message[1] as "error" | "warning", message: message[2] };
      continue;
    }
    const place = rustPlace.exec(line);
    if (place) {
      if (rust) {
        problems.push({ file: place[1], line: Number(place[2]), column: Number(place[3]), ...rust });
        rust = undefined; // further places belong to notes
      }
      continue;
    }
    const m = position.exec(line);
    if (m && m[4] !== "note") {
      problems.push({
        file: m[1],
        line: Number(m[2]),
        column: Number(m[3]),
        severity: m[4] === "warning" ? "warning" : "error",
        message: m[5],
      });
    }
  }
  return problems;
}

/** The file on this machine, or undefined for one that exists only in the container. */
export function localFile(report: Report, file: string): string | undefined {
  if (path.posix.isAbsolute(file)) {
    return file.startsWith("/work/") ? path.join(report.project, file.slice("/work/".length)) : undefined;
  }
  const inside = path.posix.normalize(path.posix.join(report.directory || ".", file));
  return inside.startsWith("../") ? undefined : path.join(report.project, inside);
}

/**
 * Fills the Problems panel. The same problem on several distributions becomes one
 * entry that names all of them.
 */
export function showProblems(collection: vscode.DiagnosticCollection, report: Report): void {
  const entries = new Map<string, { file: string; problem: Problem; distributions: string[] }>();
  for (const result of report.results) {
    // The output of a command such as make is in the run.
    const step = result.build ?? (report.command ? result.run : undefined);
    if (!step) {
      continue;
    }
    for (const problem of parseProblems(`${step.stderr}\n${step.stdout}`)) {
      const file = localFile(report, problem.file);
      if (!file) {
        continue;
      }
      const key = JSON.stringify([file, problem.line, problem.column, problem.severity, problem.message]);
      const entry = entries.get(key) ?? { file, problem, distributions: [] };
      if (!entry.distributions.includes(result.distribution)) {
        entry.distributions.push(result.distribution);
      }
      entries.set(key, entry);
    }
  }
  const files = new Map<string, vscode.Diagnostic[]>();
  for (const { file, problem, distributions } of entries.values()) {
    const start = new vscode.Position(Math.max(0, problem.line - 1), Math.max(0, problem.column - 1));
    const diagnostic = new vscode.Diagnostic(
      new vscode.Range(start, start),
      `${problem.message} (${distributions.join(", ")})`,
      problem.severity === "error" ? vscode.DiagnosticSeverity.Error : vscode.DiagnosticSeverity.Warning,
    );
    diagnostic.source = "DistroLab";
    files.set(file, [...(files.get(file) ?? []), diagnostic]);
  }
  collection.clear();
  for (const [file, diagnostics] of files) {
    collection.set(vscode.Uri.file(file), diagnostics);
  }
}
