import { spawnSync } from 'node:child_process';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';

const SPA_SHELL_STUB_CONTENT = '<!-- Development SPA shell stub -->\n';
// Must match DevStubMarkerFilename in internal/config/config.go.
export const DEV_STUB_MARKER_FILENAME = '.streamfile-dev-stub';

export async function buildDevBackend(projectDirectory) {
  const extension = process.platform === 'win32' ? '.exe' : '';
  const binaryPath = path.join(os.tmpdir(), `streamfile-server-dev-${process.pid}${extension}`);
  const result = spawnSync('go', ['build', '-o', binaryPath, './cmd/streamfile-server'], {
    cwd: projectDirectory,
    stdio: 'inherit'
  });
  if (result.error) throw result.error;
  if (result.status !== 0) {
    throw new Error(`go build exited with status ${result.status}`);
  }
  return binaryPath;
}

export async function removeDevBackend(binaryPath) {
  try {
    await fs.rm(binaryPath, { force: true });
  } catch {
    // Best-effort cleanup of the temporary dev binary.
  }
}

async function isDevelopmentStubContent(filePath) {
  try {
    return (await fs.readFile(filePath, 'utf-8')) === SPA_SHELL_STUB_CONTENT;
  } catch {
    return false;
  }
}

export async function ensureDevSpaShell(label) {
  const publicDir = path.join(os.homedir(), '.local', 'stream-file-server', 'public');
  const stubs = ['index.html', '404-index.html'];

  for (const name of stubs) {
    if (await isDevelopmentStubContent(path.join(publicDir, name))) continue;
    try {
      await fs.access(path.join(publicDir, name));
      // The directory holds a real public override; leave it untouched.
      return;
    } catch {
      // Missing file: it will be created below.
    }
  }

  for (const name of stubs) {
    const filePath = path.join(publicDir, name);
    if (await isDevelopmentStubContent(filePath)) continue;
    await fs.mkdir(publicDir, { recursive: true });
    await fs.writeFile(filePath, SPA_SHELL_STUB_CONTENT, 'utf-8');
    console.log(`[${label}] Created stub public/${name} in ${publicDir} for development`);
  }

  const markerPath = path.join(publicDir, DEV_STUB_MARKER_FILENAME);
  try {
    await fs.access(markerPath);
  } catch {
    await fs.writeFile(
      markerPath,
      'Created by the StreamFile dev launchers so packaged servers ignore this stub directory.\nDelete this file to keep this directory as a real public override.\n',
      'utf-8'
    );
    console.log(`[${label}] Marked ${publicDir} as a development stub directory`);
  }
  console.log(`[${label}] Note: packaged servers automatically ignore this stub directory`);
}
