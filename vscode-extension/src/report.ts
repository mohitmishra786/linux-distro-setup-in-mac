// The part of the command's JSON output that the extension reads. The command
// raises "schema" when a field changes its meaning.

export const schema = 1;

export type Status = "pass" | "fail" | "timeout" | "not available" | "error";

export interface Step {
  command: string[];
  exit_code: number;
  signal?: string;
  duration_seconds: number;
  stdout: string;
  stderr: string;
  truncated: boolean;
}

export interface Result {
  distribution: string;
  title: string;
  arch: string;
  emulated: boolean;
  status: Status;
  reason?: string;
  compiler?: string;
  build?: Step;
  run?: Step;
}

export interface Property {
  name: string;
  differs: boolean;
  expected: boolean;
  values: { value: string; distributions: string[] }[];
  explanation: string;
}

export interface Report {
  schema: number;
  distrolab_version: string;
  project: string;
  directory: string;
  files?: string[];
  command?: string[];
  passed: boolean;
  results: Result[];
  properties?: Property[];
}

export interface Distribution {
  name: string;
  title: string;
  architectures: string[];
  default: boolean;
}

/** Reads the output of the command, or says why it cannot be used. */
export function parse<T extends { schema: number }>(text: string): T {
  let data: T;
  try {
    data = JSON.parse(text) as T;
  } catch {
    throw new Error("The distrolab command did not print valid JSON.");
  }
  if (data.schema !== schema) {
    throw new Error(
      `This extension reads version ${schema} of the command's output, and the command writes version ${data.schema}. Update both.`,
    );
  }
  return data;
}

/** What a step printed, with the command and its exit status around it. */
export function stepText(step: Step): string {
  const lines = [`$ ${step.command.join(" ")}`];
  for (const text of [step.stdout, step.stderr]) {
    if (text) {
      lines.push(text.replace(/\n$/, ""));
    }
  }
  if (step.truncated) {
    lines.push("(more output was dropped)");
  }
  lines.push(`exit status ${step.exit_code}${step.signal ? ` (${step.signal})` : ""}`);
  return lines.join("\n") + "\n";
}

/** What the program itself printed. Two of these are compared side by side. */
export function programText(step: Step | undefined): string {
  return step ? step.stdout + step.stderr : "";
}

/** The differences as a Markdown page. */
export function comparison(report: Report): string {
  const subject = report.files?.join(" ") ?? report.command?.join(" ") ?? "";
  const cell = (text: string) => text.replace(/[\\|`*_<>[\]]/g, "\\$&").replace(/\n/g, " ");
  const differing = (report.properties ?? []).filter((p) => p.differs);
  const out = [`# Comparison of ${cell(subject)}`, ""];
  for (const r of report.results.filter((r) => r.status !== "pass")) {
    out.push(`**${cell(r.distribution)}: ${r.status}.** ${cell(r.reason ?? "")}`, "");
  }
  if (differing.length === 0) {
    out.push("Nothing differs in the properties that were compared.", "");
    return out.join("\n");
  }
  out.push("| Property | Value | Distributions |", "|---|---|---|");
  for (const p of differing) {
    p.values.forEach((v, i) => {
      const name = i === 0 ? cell(p.name) + (p.expected ? " (expected)" : "") : "";
      out.push(`| ${name} | ${cell(v.value)} | ${v.distributions.map(cell).join(", ")} |`);
    });
  }
  out.push("");
  for (const p of differing) {
    out.push(`- **${cell(p.name)}:** ${cell(p.explanation)}`);
  }
  out.push("");
  return out.join("\n");
}
