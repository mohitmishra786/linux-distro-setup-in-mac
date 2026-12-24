import { spawn } from "node:child_process";
import * as fs from "node:fs/promises";
import * as os from "node:os";
import * as path from "node:path";

const exe = process.platform === "win32" ? "distrolab.exe" : "distrolab";

/**
 * The search path for the command and for the container engine. An editor started
 * from the macOS Dock does not always see the directories of Homebrew and Go.
 */
export function searchPath(): string[] {
  const dirs = (process.env.PATH ?? "").split(path.delimiter).filter(Boolean);
  const extra = [path.join(os.homedir(), "go", "bin")];
  if (process.platform !== "win32") {
    extra.push("/opt/homebrew/bin", "/usr/local/bin");
  }
  return [...dirs, ...extra.filter((d) => !dirs.includes(d))];
}

export async function isFile(file: string): Promise<boolean> {
  try {
    return (await fs.stat(file)).isFile();
  } catch {
    return false;
  }
}

/** Looks for the command in the directories, and then for the downloaded one. */
export async function find(dirs: string[], downloaded: string): Promise<string | undefined> {
  for (const file of [...dirs.map((d) => path.join(d, exe)), path.join(downloaded, exe)]) {
    if (await isFile(file)) {
      return file;
    }
  }
  return undefined;
}

export interface Outcome {
  /** null when the command was ended by a signal. */
  status: number | null;
  stdout: string;
  stderr: string;
}

/**
 * Runs the command to its end. A cancelled run also ends by itself, after the
 * command has removed its containers, so that nothing is left when this returns.
 */
export function run(
  file: string,
  args: string[],
  cwd: string | undefined,
  onLine: (line: string) => void,
  onCancel: (stop: () => void) => void,
): Promise<Outcome> {
  return new Promise((resolve, reject) => {
    const child = spawn(file, args, {
      cwd,
      env: { ...process.env, PATH: searchPath().join(path.delimiter), DISTROLAB_STOP_WITH_STDIN: "1" },
      windowsHide: true,
    });
    const stdout: Buffer[] = [];
    let stderr = "";
    let line = "";
    child.stdout.on("data", (data: Buffer) => stdout.push(data));
    child.stderr.setEncoding("utf8");
    child.stderr.on("data", (text: string) => {
      stderr += text;
      const lines = (line + text).split("\n");
      line = lines.pop() ?? "";
      lines.forEach(onLine);
    });
    child.stdin.on("error", () => undefined); // it ended on its own
    child.on("error", reject);
    child.on("close", (status) => resolve({ status, stdout: Buffer.concat(stdout).toString("utf8"), stderr }));
    onCancel(() => child.stdin.end());
  });
}
