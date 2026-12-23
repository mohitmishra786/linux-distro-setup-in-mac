import { readdirSync } from "node:fs";
import { build } from "esbuild";

const production = process.argv.includes("--production");
const common = {
  bundle: true,
  platform: "node",
  format: "cjs",
  target: "node20",
  external: ["vscode", "mocha"],
  sourcemap: !production,
  minify: production,
  logLevel: "info",
};

await build({ ...common, entryPoints: ["src/extension.ts"], outfile: "dist/extension.js" });

if (process.argv.includes("--tests")) {
  const tests = readdirSync("test/suite").map((name) => `test/suite/${name}`);
  await build({ ...common, entryPoints: tests, outdir: "dist-test" });
}
