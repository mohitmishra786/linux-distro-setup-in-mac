// What a new user does: get the command through the extension, then use it.
const assert = require("node:assert/strict");
const { execFileSync } = require("node:child_process");
const { readdirSync } = require("node:fs");
const path = require("node:path");
const vscode = require("vscode");

exports.run = async () => {
  const extension = vscode.extensions.getExtension("mohitmishra.distrolab");
  assert.ok(extension, "the extension is not installed");
  const { version } = extension.packageJSON;
  console.log(`Extension ${version} in ${extension.extensionPath}`);
  assert.equal(path.basename(extension.extensionPath), `mohitmishra.distrolab-${version}`);

  await vscode.commands.executeCommand("distrolab.download");
  const [directory, ...others] = readdirSync(process.env.STORAGE);
  assert.deepEqual(others, []);
  const file = path.join(process.env.STORAGE, directory, process.platform === "win32" ? "distrolab.exe" : "distrolab");
  const printed = execFileSync(file, ["--version"], { encoding: "utf8" });
  console.log(printed);
  // The version that the extension pins, which can be older than the newest release.
  assert.ok(printed.includes(directory.replace("distrolab-", "")));

  // The other runners have no engine for Linux containers.
  if (process.platform !== "linux") {
    return;
  }
  await vscode.workspace
    .getConfiguration("distrolab")
    .update("distributions", ["alpine", "debian-stable"], vscode.ConfigurationTarget.Global);
  const source = vscode.Uri.joinPath(vscode.workspace.workspaceFolders[0].uri, "hello.c");
  const run = await vscode.commands.executeCommand("distrolab.run", source);
  const results = run?.results.map((r) => [r.distribution, r.status]);
  console.log(JSON.stringify(results));
  assert.deepEqual(results, [["alpine", "pass"], ["debian-stable", "pass"]]);
  const diff = await vscode.commands.executeCommand("distrolab.diff", source);
  assert.ok(diff?.properties.some((p) => p.name === "c library" && p.differs));
};
