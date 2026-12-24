import * as assert from "node:assert/strict";
import * as path from "node:path";
import * as vscode from "vscode";
import type { Api } from "../src/extension";

export function extension(): vscode.Extension<Api> {
  const found = vscode.extensions.getExtension<Api>("mohitmishra.distrolab");
  assert.ok(found);
  return found;
}

/** A file of test/testdata. */
export function project(file: string): vscode.Uri {
  return vscode.Uri.file(path.join(extension().extensionPath, "test", "testdata", file));
}

export async function command<T>(name: string, ...args: unknown[]): Promise<T | undefined> {
  return vscode.commands.executeCommand<T>(name, ...args);
}

const originals: (() => void)[] = [];

/** Replaces a function of the VS Code API until restore is called. */
export function replace(object: object, name: string, value: unknown): void {
  const old = Object.getOwnPropertyDescriptor(object, name);
  assert.ok(old);
  originals.push(() => Object.defineProperty(object, name, old));
  Object.defineProperty(object, name, { configurable: true, enumerable: true, writable: true, value });
}

export function restore(): void {
  for (const undo of originals.splice(0).reverse()) {
    undo();
  }
}
