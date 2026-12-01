#!/usr/bin/env node
// gmail-tui bin shim — resolves the platform binary from the matching
// optionalDependency (gmail-tui-<platform>) and execs it. No downloads,
// no dependencies: works the same under npm, bun, pnpm and yarn (the
// turbo/esbuild platform-package model, adapted from kora's CLI shim).
'use strict';

const { spawn } = require('child_process');
const path = require('path');

function targetFor(platform, arch) {
  if (platform === 'darwin' && arch === 'arm64') return 'gmail-tui-darwin-arm64';
  if (platform === 'darwin' && arch === 'x64') return 'gmail-tui-darwin-x64';
  if (platform === 'linux' && arch === 'x64') return 'gmail-tui-linux-x64';
  if (platform === 'linux' && arch === 'arm64') return 'gmail-tui-linux-arm64';
  if (platform === 'win32' && arch === 'x64') return 'gmail-tui-windows-x64';
  return null;
}

const target = targetFor(process.platform, process.arch);
if (!target) {
  console.error('gmail-tui: no binary for ' + process.platform + '-' + process.arch +
    ' — supported: macOS arm64/x64, Linux x64/arm64, Windows x64' +
    ' (https://github.com/andsigno82/gmail-tui/releases)');
  process.exit(1);
}

let bin;
try {
  bin = path.join(path.dirname(require.resolve(target + '/package.json')), 'bin',
    'gmail-tui' + (process.platform === 'win32' ? '.exe' : ''));
} catch (e) {
  console.error('gmail-tui: platform package missing (' + target + ')' +
    ' — reinstall without --no-optional / --omit=optional, or download the binary' +
    ' from https://github.com/andsigno82/gmail-tui/releases');
  process.exit(1);
}

const child = spawn(bin, process.argv.slice(2), { stdio: 'inherit' });
child.on('exit', (code, signal) => {
  if (signal) {
    process.kill(process.pid, signal);
  } else {
    process.exit(code == null ? 1 : code);
  }
});
