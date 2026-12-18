import { spawnSync } from 'node:child_process';
import fs from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { cleanEmbeddedAssets, prepareEmbeddedAssets } from './embed.ts';

const projectDirectory = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const distDirectory = path.join(projectDirectory, 'dist');
const binDirectory = path.join(distDirectory, 'bin');

const targets = [
  { goos: 'windows', goarch: 'amd64', suffix: 'windows-x64', extension: '.exe' },
  { goos: 'linux', goarch: 'amd64', suffix: 'linux-x64', extension: '' },
  { goos: 'linux', goarch: 'arm64', suffix: 'linux-arm64', extension: '' },
  { goos: 'darwin', goarch: 'arm64', suffix: 'darwin-arm64', extension: '' }
];

function run(
  command: string,
  args: string[],
  options: { env?: Record<string, string> } = {}
): void {
  const result = spawnSync(command, args, {
    cwd: projectDirectory,
    env: { ...process.env, ...options.env },
    stdio: 'inherit'
  });
  if (result.error) throw result.error;
  if (result.status !== 0) {
    throw new Error(`[binaries] Command failed (${result.status}): ${command} ${args.join(' ')}`);
  }
}

async function main(): Promise<void> {
  console.log('[binaries] Building dist/public and the local Go binary first');
  run('bun', ['run', 'build']);

  const version = (await fs.readFile(path.join(projectDirectory, 'VERSION'), 'utf-8')).trim();
  if (!/^\d+\.\d+\.\d+$/.test(version)) {
    throw new Error(`[binaries] VERSION must be a semantic version, got: ${version}`);
  }
  await fs.rm(binDirectory, { recursive: true, force: true });
  await fs.mkdir(binDirectory, { recursive: true });

  await prepareEmbeddedAssets(projectDirectory);
  try {
    for (const { goos, goarch, suffix, extension } of targets) {
      const outfile = path.join(binDirectory, `streamfile-server-${version}-${suffix}${extension}`);
      run(
        'go',
        ['build', '-trimpath', '-buildvcs=false', '-ldflags', '-s -w', '-o', outfile, './cmd/streamfile-server'],
        {
          env: {
            CGO_ENABLED: '0',
            GOOS: goos,
            GOARCH: goarch
          }
        }
      );
      const stats = await fs.stat(outfile);
      console.log(
        `[binaries] Built ${path.basename(outfile)} (${Math.round(stats.size / 1024 / 1024)} MB)`
      );
    }
  } finally {
    await cleanEmbeddedAssets(projectDirectory);
  }

  for (const { suffix, extension } of targets) {
    const artifact = path.join(binDirectory, `streamfile-server-${version}-${suffix}${extension}`);
    const stats = await fs.stat(artifact);
    if (stats.size === 0) throw new Error(`[binaries] Empty artifact: ${artifact}`);
  }
  console.log('[binaries] Verified standalone binaries');
}

await main();
