import * as assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { createHash } from "node:crypto";
import * as fs from "node:fs/promises";
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import * as os from "node:os";
import * as path from "node:path";
import { promisify } from "node:util";
import { find } from "../../src/command";
import { archiveName, download, type Release } from "../../src/download";
import pinned from "../../src/release.json";

describe("Download", () => {
  const program = process.platform === "win32" ? "distrolab.exe" : "distrolab";
  let tmp: string;
  let server: Server;
  let release: Release;

  before(async () => {
    tmp = await fs.mkdtemp(path.join(os.tmpdir(), "dl-download-"));
    const name = archiveName("9.9.9", process.platform, process.arch);
    assert.ok(name);
    await fs.writeFile(path.join(tmp, program), "the command");
    const tar = process.platform === "win32" ? "C:\\Windows\\System32\\tar.exe" : "tar";
    await promisify(execFile)(tar, ["-a", "-cf", name, program], { cwd: tmp });
    const data = await fs.readFile(path.join(tmp, name));
    await fs.rm(path.join(tmp, program));
    server = createServer((request, response) => {
      const found = request.url === `/${name}`;
      response.writeHead(found ? 200 : 404);
      response.end(found ? data : "");
    });
    await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
    release = {
      version: "9.9.9",
      url: `http://127.0.0.1:${(server.address() as AddressInfo).port}`,
      sha256: { [name]: createHash("sha256").update(data).digest("hex") },
    };
  });

  after(async () => {
    server.close();
    await fs.rm(tmp, { recursive: true, force: true });
  });

  it("unpacks the command, which is then found", async () => {
    const dir = path.join(tmp, "good", "distrolab-9.9.9");
    await download(release, dir);
    assert.deepEqual(await fs.readdir(dir), [program]);
    assert.equal(await find([tmp], dir), path.join(dir, program));
    await download(release, dir); // again, over the first one
    assert.deepEqual(await fs.readdir(path.dirname(dir)), ["distrolab-9.9.9"]);
  });

  it("refuses a file with another checksum", async () => {
    const dir = path.join(tmp, "bad", "distrolab-9.9.9");
    const sha256 = Object.fromEntries(Object.keys(release.sha256).map((name) => [name, "0".repeat(64)]));
    await assert.rejects(download({ ...release, sha256 }, dir), /checksum/);
    await assert.rejects(fs.stat(path.dirname(dir)));
  });

  it("reports a failed request", async () => {
    await assert.rejects(download({ ...release, url: `${release.url}/none` }, path.join(tmp, "none")), /HTTP status 404/);
  });

  it("has a checksum for every system that VS Code runs on", () => {
    for (const [platform, arch] of [
      ["linux", "x64"],
      ["linux", "arm64"],
      ["darwin", "x64"],
      ["darwin", "arm64"],
      ["win32", "x64"],
      ["win32", "arm64"],
    ]) {
      const name = archiveName(pinned.version, platform, arch);
      assert.match((pinned.sha256 as Record<string, string>)[name ?? ""] ?? "", /^[0-9a-f]{64}$/, `${platform} ${arch}`);
    }
    assert.equal(archiveName("1.0.0", "freebsd", "x64"), undefined);
  });
});
