// Runs the compiled 1.0.7 extension code against a stand-in for the vscode
// module and shows faults 4, 7, 8 and 9.
//
// Usage: node extension-faults.js <extension directory> <scratch directory>
'use strict';

const { execFileSync, spawnSync } = require('child_process');
const fs = require('fs');
const Module = require('module');
const path = require('path');

const [extensionPath, scratch] = process.argv.slice(2);
let failures = 0;

const vscode = {
    extensions: { getExtension: () => ({ extensionPath }) },
    window: { createOutputChannel: () => channel },
};
const channel = { append() {}, appendLine() {}, show() {}, clear() {} };

const load = Module._load;
Module._load = (request, ...rest) => (request === 'vscode' ? vscode : load(request, ...rest));

const out = path.join(extensionPath, 'out', 'utils');
const { prepareSourceFile, executeScriptStream } = require(path.join(out, 'scripts.js'));
const { checkContainersRunning } = require(path.join(out, 'docker.js'));

function result(number, reproduced, evidence) {
    if (!reproduced) failures += 1;
    console.log(`${reproduced ? 'REPRODUCED' : 'NOT REPRODUCED'} ${number}: ${evidence}`);
}

function write(file, text) {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, text);
    return file;
}

async function main() {
    const code = path.join(extensionPath, 'bundled', 'code');

    // 4: a program with its own header.
    const app = path.join(scratch, 'app');
    write(path.join(app, 'greet.h'), '#define GREETING "hi"\n');
    const source = write(
        path.join(app, 'greet.c'),
        '#include <stdio.h>\n#include "greet.h"\nint main(void) { puts(GREETING); }\n');
    prepareSourceFile(source);
    const compile = spawnSync('docker', [
        'run', '--rm', '-v', `${code}:/code:ro`, 'alpine:3.23', 'sh', '-c',
        'apk add -q gcc musl-dev && gcc -o /tmp/greet /code/greet.c',
    ], { encoding: 'utf8' });
    const missing = compile.stderr.split('\n').find((line) => line.includes('greet.h: No such file')) || '';
    result(4, compile.status !== 0 && missing !== '',
        `copied files: ${fs.readdirSync(code).join(', ')}; ${missing.trim()}`);

    // 7: two files with the same name from different projects.
    prepareSourceFile(write(path.join(scratch, 'one', 'main.c'), 'first\n'));
    prepareSourceFile(write(path.join(scratch, 'two', 'main.c'), 'second\n'));
    const kept = fs.readFileSync(path.join(code, 'main.c'), 'utf8').trim();
    result(7, kept === 'second' && code.startsWith(extensionPath),
        `both files were written to <extension>/bundled/code/main.c, which now holds the ${kept} one`);

    // 8: a file name with a ";" in it. Any engine will do: the name breaks out
    // before a container is involved.
    const marker = path.join(extensionPath, 'bundled', 'injected');
    const relative = prepareSourceFile(write(path.join(scratch, 'odd', 'a;touch injected;.c'), 'int main;\n'));
    await executeScriptStream('compile-and-run.sh', ['ubuntu', relative], channel);
    result(8, fs.existsSync(marker), `opening "a;touch injected;.c" ran the command "touch injected"`);

    // 9: one running container out of fifteen.
    const bin = path.join(scratch, 'one-container');
    write(path.join(bin, 'docker'), '#!/bin/sh\necho linux-book-alpine\n');
    fs.chmodSync(path.join(bin, 'docker'), 0o755);
    process.env.PATH = `${bin}:${process.env.PATH}`;
    result(9, await checkContainersRunning() === true,
        'with only linux-book-alpine up, checkContainersRunning() returns true');

    process.exit(failures === 0 ? 0 : 1);
}

main().catch((error) => {
    console.log(`NOT REPRODUCED 4 7 8 9: ${error.message}`);
    process.exit(1);
});
