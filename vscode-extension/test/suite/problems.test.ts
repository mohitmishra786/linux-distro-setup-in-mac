import * as assert from "node:assert/strict";
import * as path from "node:path";
import { localFile, parseProblems } from "../../src/problems";
import type { Report } from "../../src/report";

describe("Compiler output", () => {
  it("gcc", () => {
    const text = [
      "./main.c: In function 'main':",
      "./main.c:3:12: error: 'x' undeclared (first use in this function)",
      "    3 |     return x;",
      "./main.c:3:12: note: each undeclared identifier is reported only once",
      "include/a.h:7:1: warning: unused variable 'y' [-Wunused-variable]",
      "./main.c:2:10: fatal error: execinfo.h: No such file or directory",
    ].join("\n");
    assert.deepEqual(parseProblems(text), [
      { file: "./main.c", line: 3, column: 12, severity: "error", message: "'x' undeclared (first use in this function)" },
      { file: "include/a.h", line: 7, column: 1, severity: "warning", message: "unused variable 'y' [-Wunused-variable]" },
      { file: "./main.c", line: 2, column: 10, severity: "error", message: "execinfo.h: No such file or directory" },
    ]);
  });

  it("rustc", () => {
    const text = [
      "error[E0425]: cannot find value `missing` in this scope",
      " --> ./main.rs:3:20",
      "  |",
      "3 |     println!(\"{}\", missing);",
      "",
      "warning: unused variable: `unused`",
      " --> ./main.rs:2:9",
      "note: something else",
      " --> ./other.rs:1:1",
      "",
      "error: aborting due to 1 previous error; 1 warning emitted",
    ].join("\n");
    assert.deepEqual(parseProblems(text), [
      { file: "./main.rs", line: 3, column: 20, severity: "error", message: "cannot find value `missing` in this scope" },
      { file: "./main.rs", line: 2, column: 9, severity: "warning", message: "unused variable: `unused`" },
    ]);
  });

  it("go", () => {
    assert.deepEqual(parseProblems("# command-line-arguments\n./main.go:4:2: undefined: missing\n"), [
      { file: "./main.go", line: 4, column: 2, severity: "error", message: "undefined: missing" },
    ]);
  });
});

describe("Files named by a compiler", () => {
  const project = path.resolve("/tmp/a project");
  const report = { project, directory: "src" } as Report;

  it("start in the directory of the run", () => {
    assert.equal(localFile(report, "./main.c"), path.join(project, "src", "main.c"));
    assert.equal(localFile(report, "../include/a.h"), path.join(project, "include", "a.h"));
    assert.equal(localFile({ ...report, directory: "." }, "main.c"), path.join(project, "main.c"));
  });

  it("in the container's copy belong to the project", () => {
    assert.equal(localFile(report, "/work/include/a.h"), path.join(project, "include", "a.h"));
  });

  it("outside the project are left out", () => {
    assert.equal(localFile(report, "/usr/include/stdio.h"), undefined);
    assert.equal(localFile(report, "../../a.h"), undefined);
  });
});
