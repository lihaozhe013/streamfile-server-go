import { spawn } from 'node:child_process';
import path from 'node:path';
import process from 'node:process';
import { fileURLToPath } from 'node:url';
import { buildDevBackend, ensureDevSpaShell, removeDevBackend } from './dev-shared.mjs';

const projectDirectory = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');

await ensureDevSpaShell('backend_dev');

let binaryPath;
try {
  binaryPath = await buildDevBackend(projectDirectory);
} catch (error) {
  console.error(`[backend_dev] Failed to build backend: ${error.message}`);
  process.exit(1);
}

const child = spawn(binaryPath, [], {
  cwd: projectDirectory,
  env: process.env,
  stdio: 'inherit'
});

let shuttingDown = false;

function stopChild(signal) {
  if (shuttingDown) return;
  shuttingDown = true;
  if (!child.killed) child.kill(signal);
}

for (const signal of ['SIGINT', 'SIGTERM']) {
  process.once(signal, () => stopChild(signal));
}

child.on('error', (error) => {
  console.error(`[backend_dev] Failed to start: ${error.message}`);
  process.exitCode = 1;
});

child.on('exit', async (code, signal) => {
  await removeDevBackend(binaryPath);
  if (shuttingDown) return;
  process.exitCode = code ?? (signal ? 1 : 0);
});
