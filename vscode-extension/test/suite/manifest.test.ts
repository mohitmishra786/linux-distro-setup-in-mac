import * as assert from "node:assert/strict";
import * as fs from "node:fs";
import * as path from "node:path";
import * as vscode from "vscode";

const extension = vscode.extensions.getExtension("mohitmishra.distrolab");
assert.ok(extension, "the identifier has changed");
const manifest = extension.packageJSON;
const root = extension.extensionPath;

describe("Manifest", () => {
  it("does not start with the editor or with a source file", () => {
    assert.deepEqual(manifest.activationEvents, []);
  });

  it("does not run in an untrusted or a virtual workspace", () => {
    assert.equal(manifest.capabilities.untrustedWorkspaces.supported, false);
    assert.equal(manifest.capabilities.virtualWorkspaces.supported, false);
  });

  it("does not let a workspace choose the program to run", () => {
    assert.equal(manifest.contributes.configuration.properties["distrolab.path"].scope, "machine");
  });

  it("lists every command that exists, and no other", async () => {
    await extension.activate();
    const registered = (await vscode.commands.getCommands()).filter((c) => /^_?distrolab\.(?!results)/.test(c));
    const listed = manifest.contributes.commands.map((c: { command: string }) => c.command);
    assert.deepEqual(registered.sort(), listed.sort());
  });

  it("holds no shell script and no compose file", () => {
    const found = (fs.readdirSync(root, { recursive: true }) as string[]).filter(
      (f) => !/^(node_modules|\.vscode-test|test)\b/.test(f) && /\.sh$|compose.*\.ya?ml$|Makefile$/.test(f),
    );
    assert.deepEqual(found, []);
  });
});

// Version 1.0.7 described settings and features that did not exist.
describe("README", () => {
  const readme = fs.readFileSync(path.join(root, "README.md"), "utf8");
  const code = ["extension.ts", "results.ts", "problems.ts"]
    .map((f) => fs.readFileSync(path.join(root, "src", f), "utf8"))
    .join("\n");

  it("names every command by its title, and no other", () => {
    const titles = manifest.contributes.commands
      .filter((c: { command: string }) => !c.command.startsWith("_"))
      .map((c: { title: string }) => `DistroLab: ${c.title}`);
    const named = [...readme.matchAll(/`(DistroLab: [^`]+)`/g)].map((m) => m[1]);
    assert.deepEqual([...new Set(named)].sort(), titles.sort());
  });

  it("names every setting, and no other", () => {
    const settings = Object.keys(manifest.contributes.configuration.properties);
    const named = [...readme.matchAll(/`"?(distrolab\.\w+)"?`/g)].map((m) => m[1]).filter((n) => n !== "distrolab.toml");
    assert.deepEqual([...new Set(named)].sort(), settings.sort());
    for (const setting of settings) {
      assert.match(code, new RegExp(`"${setting.split(".")[1]}"`), `${setting} is not read anywhere`);
    }
  });

  it("does not repeat a number of distributions", () => {
    assert.doesNotMatch(readme + manifest.description, /\d+ (Linux )?distributions/i);
  });

  it("shows only images that exist", () => {
    for (const [, file] of readme.matchAll(/!\[[^\]]*\]\((images\/[^)]+)\)/g)) {
      assert.ok(fs.existsSync(path.join(root, file)), file);
    }
  });
});
