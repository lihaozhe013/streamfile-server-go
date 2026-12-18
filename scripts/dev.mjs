import { spawn } from 'node:child_process';
import process from 'node:process';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { buildDevBackend, ensureDevSpaShell, removeDevBackend } from './dev-shared.mjs';

const projectDirectory = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const backendUrl = process.env.BACKEND_URL ?? 'http://127.0.0.1:3000';

await ensureDevSpaShell('global_dev');

let backendBinary;
try {
  backendBinary = await buildDevBackend(projectDirectory);
} catch (error) {
  console.error(`[global_dev] Failed to build backend: ${error.message}`);
  process.exit(1);
}

const commands = [
  {
    label: 'backend',
    command: backendBinary,
    args: [],
    cwd: projectDirectory,
    env: process.env,
    inheritStdout: true
  },
  {
    label: 'frontend',
    command: 'bun',
    args: ['run', 'dev'],
    cwd: path.join(projectDirectory, 'src', 'frontend', 'app'),
    env: { ...process.env, BACKEND_URL: backendUrl },
    inheritStdout: false
  }
];

const children = [];
let shuttingDown = false;
let exitCode = 0;

function writePrefixed(label, chunk) {
  const lines = String(chunk).split(/(?<=\n)/);
  for (const line of lines) {
    if (line) process.stdout.write(`[${label}] ${line}`);
  }
}

function stopChildren(signal = 'SIGTERM') {
  if (shuttingDown) return;
  shuttingDown = true;
  for (const child of children) {
    if (!child.killed) child.kill(signal);
  }
}

for (const { label, command, args, cwd, env, inheritStdout } of commands) {
  const child = spawn(command, args, {
    cwd,
    env,
    stdio: ['inherit', inheritStdout ? 'inherit' : 'pipe', 'pipe']
  });
  children.push(child);

  if (child.stdout) {
    child.stdout.on('data', (chunk) => writePrefixed(label, chunk));
  }
  child.stderr.on('data', (chunk) => writePrefixed(label, chunk));
  child.on('error', (error) => {
    console.error(`[global_dev] ${label} failed to start: ${error.message}`);
    exitCode = 1;
    stopChildren();
  });
  child.on('exit', (code, signal) => {
    if (shuttingDown) return;
    if (code !== 0) {
      exitCode = code ?? 1;
      console.error(`[global_dev] ${label} exited with ${signal ?? `code ${code}`}`);
    }
    stopChildren();
  });
}

for (const signal of ['SIGINT', 'SIGTERM']) {
  process.once(signal, () => stopChildren(signal));
}

await new Promise((resolve) => {
  let remaining = children.length;
  for (const child of children) {
    child.once('exit', () => {
      remaining -= 1;
      if (remaining === 0) resolve();
    });
  }
});

await removeDevBackend(backendBinary);
process.exitCode = exitCode;
