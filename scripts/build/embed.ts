import fs from 'node:fs/promises';
import path from 'node:path';

export function embeddedAssetsDirectory(projectDirectory: string): string {
  return path.join(projectDirectory, 'internal', 'webui', 'assets');
}

export async function cleanEmbeddedAssets(projectDirectory: string): Promise<void> {
  const directory = embeddedAssetsDirectory(projectDirectory);
  await fs.mkdir(directory, { recursive: true });
  const entries = await fs.readdir(directory);
  for (const entry of entries) {
    if (entry !== '.gitkeep') {
      await fs.rm(path.join(directory, entry), { recursive: true, force: true });
    }
  }
  const keep = path.join(directory, '.gitkeep');
  try {
    await fs.access(keep);
  } catch {
    await fs.writeFile(keep, '', 'utf-8');
  }
}

export async function prepareEmbeddedAssets(projectDirectory: string): Promise<void> {
  const source = path.join(projectDirectory, 'dist', 'public');
  const target = embeddedAssetsDirectory(projectDirectory);
  try {
    await fs.access(path.join(source, 'index.html'));
  } catch {
    throw new Error(`[build] Frontend output is missing at ${source}; build the frontend first`);
  }
  await cleanEmbeddedAssets(projectDirectory);
  await fs.cp(source, target, { recursive: true, force: true });
  await fs.access(path.join(target, 'index.html'));
}
