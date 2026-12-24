import { execFile } from "node:child_process";
import { createHash } from "node:crypto";
import * as fs from "node:fs/promises";
import * as path from "node:path";
import { promisify } from "node:util";

/** One release of the command, with the checksums of its archives. */
export interface Release {
  version: string;
  url: string; // the directory that holds the archives
  sha256: Record<string, string>; // by archive name
}

/** The archive for a machine, or undefined when there is none. */
export function archiveName(version: string, platform: string, arch: string): string | undefined {
  const os = { linux: "linux", darwin: "darwin", win32: "windows" }[platform];
  // Windows on Arm runs x64 programs.
  const cpu = platform === "win32" ? "amd64" : { x64: "amd64", arm64: "arm64" }[arch];
  if (!os || !cpu) {
    return undefined;
  }
  return `distrolab_${version}_${os}_${cpu}.${os === "windows" ? "zip" : "tar.gz"}`;
}

/**
 * Downloads the archive for this machine into dir, compares its checksum with the
 * one that came with the extension, and unpacks the command. Nothing is unpacked
 * when the checksum is wrong.
 */
export async function download(release: Release, dir: string, signal?: AbortSignal): Promise<void> {
  const name = archiveName(release.version, process.platform, process.arch);
  const want = name && release.sha256[name];
  if (!name || !want) {
    throw new Error(`There is no release of distrolab for ${process.platform} on ${process.arch}.`);
  }
  const response = await fetch(`${release.url}/${name}`, { signal });
  if (!response.ok) {
    throw new Error(`Downloading ${name} failed with HTTP status ${response.status}.`);
  }
  const data = Buffer.from(await response.arrayBuffer());
  const got = createHash("sha256").update(data).digest("hex");
  if (got !== want) {
    throw new Error(`The checksum of ${name} is ${got} and should be ${want}. The file was not used.`);
  }
  await fs.mkdir(path.dirname(dir), { recursive: true });
  const tmp = await fs.mkdtemp(`${dir}-`);
  try {
    const archive = path.join(tmp, name);
    await fs.writeFile(archive, data);
    const program = process.platform === "win32" ? "distrolab.exe" : "distrolab";
    // Windows has had a tar that reads zip files since version 1803.
    const tar =
      process.platform === "win32" ? path.join(process.env.SystemRoot ?? "C:\\Windows", "System32", "tar.exe") : "tar";
    await promisify(execFile)(tar, ["-xf", name, program], { cwd: tmp });
    await fs.rm(archive);
    await fs.rm(dir, { recursive: true, force: true });
    await fs.rename(tmp, dir);
  } catch (error) {
    await fs.rm(tmp, { recursive: true, force: true });
    throw error;
  }
}
