import { spawnSync } from 'node:child_process';
import fs from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { cleanEmbeddedAssets, prepareEmbeddedAssets } from './embed.ts';

const projectDirectory = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const distDirectory = path.join(projectDirectory, 'dist');
const serverOutput = path.join(
  distDirectory,
  process.platform === 'win32' ? 'streamfile-server.exe' : 'streamfile-server'
);

function run(
  command: string,
  args: string[],
  options: { env?: Record<string, string>; cwd?: string } = {}
): void {
  const result = spawnSync(command, args, {
    cwd: options.cwd ?? projectDirectory,
    env: { ...process.env, ...options.env },
    stdio: 'inherit'
  });
  if (result.error) throw result.error;
  if (result.status !== 0) {
    throw new Error(`[build] Command failed (${result.status}): ${command} ${args.join(' ')}`);
  }
}

async function cleanBuildOwnedArtifacts(): Promise<void> {
  await fs.rm(path.join(distDirectory, 'public'), { recursive: true, force: true });
  await fs.rm(serverOutput, { force: true });
  await fs.rm(path.join(distDirectory, 'server.js'), { force: true });
  await fs.rm(path.join(distDirectory, 'default.yaml'), { force: true });
  await cleanEmbeddedAssets(projectDirectory);
}

async function verifyArtifacts(): Promise<void> {
  const required = [
    serverOutput,
    path.join(distDirectory, 'public', 'index.html'),
    path.join(distDirectory, 'public', '404-index.html')
  ];
  for (const artifact of required) {
    try {
      await fs.access(artifact);
    } catch {
      throw new Error(`[build] Required artifact is missing: ${artifact}`);
    }
  }
}

await cleanBuildOwnedArtifacts();

console.log('[build] Vetting Go backend');
run('go', ['vet', './...']);

console.log('[build] Typechecking frontend');
run('bun', ['run', '--cwd', 'src/frontend/app', 'typecheck']);

console.log('[build] Building frontend');
run('bun', ['run', '--cwd', 'src/frontend/app', 'build']);

console.log('[build] Embedding frontend assets and building Go binary');
let staged = false;
try {
  await prepareEmbeddedAssets(projectDirectory);
  staged = true;
  run(
    'go',
    ['build', '-trimpath', '-buildvcs=false', '-ldflags', '-s -w', '-o', serverOutput, './cmd/streamfile-server'],
    { env: { CGO_ENABLED: '0' } }
  );
} finally {
  if (staged) await cleanEmbeddedAssets(projectDirectory);
}

await verifyArtifacts();
console.log('[build] Verified production artifacts');
