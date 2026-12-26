import { lstat, mkdir, readdir, readFile, writeFile } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import { Problem } from './api';

export type Files = Record<string, string>;

export const FOLDERS = [
  'collections',
  'themes',
  'models',
  'snippets',
  'glossary',
  'timelines',
  'cards',
  'dashboards',
];

const isYaml = (name: string) => /\.ya?ml$/.test(name) && !name.startsWith('.');

/** The files of the content. What else there is in the folder is left alone. */
export async function readFiles(folder: string): Promise<Files> {
  const files: Files = {};
  const look = async (inside: string) => {
    let entries;
    try {
      entries = await readdir(join(folder, inside), { withFileTypes: true });
    } catch (error) {
      if (inside !== '' && (error as NodeJS.ErrnoException).code === 'ENOENT') return;
      throw new Problem(`There is no folder ${join(folder, inside)}.`);
    }
    for (const entry of entries) {
      // A link could bring something from outside of the folder.
      if (!entry.isFile() || !isYaml(entry.name)) continue;
      const name = inside === '' ? entry.name : `${inside}/${entry.name}`;
      files[name] = await readFile(join(folder, name), 'utf8');
    }
  };
  await look('');
  for (const inside of FOLDERS) await look(inside);
  return files;
}

/** Writes only what is different, and never outside of the folder. */
export async function writeFiles(folder: string, files: Files): Promise<string[]> {
  const written: string[] = [];
  for (const [name, text] of Object.entries(files).sort(([a], [b]) => (a < b ? -1 : 1))) {
    const [inside, file, ...rest] = name.split('/');
    const known =
      file === undefined
        ? isYaml(name) && /^[\w.-]+$/.test(name)
        : rest.length === 0 && FOLDERS.includes(inside!) && isYaml(file) && /^[\w.-]+$/.test(file);
    if (!known) throw new Problem(`The server sent a file with a strange name: ${shown(name)}`);
    const path = join(folder, name);
    const now = await lstat(path).catch(() => null);
    if (now !== null && !now.isFile()) throw new Problem(`${path} is not a file.`);
    if (now !== null && (await readFile(path, 'utf8')) === text) continue;
    await mkdir(dirname(path), { recursive: true });
    await writeFile(path, text);
    written.push(name);
  }
  return written;
}

/** Text of somebody else, without what a terminal would obey. */
export function shown(text: string): string {
  // eslint-disable-next-line no-control-regex
  return text.replace(/[\u0000-\u001f\u007f-\u009f]/g, ' ');
}
