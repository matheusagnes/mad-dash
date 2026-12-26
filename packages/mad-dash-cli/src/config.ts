import { chmod, mkdir, readFile, writeFile } from 'node:fs/promises';
import { homedir } from 'node:os';
import { dirname, join } from 'node:path';
import { Problem, type Access } from './api';

const file = () =>
  join(process.env.XDG_CONFIG_HOME ?? join(homedir(), '.config'), 'mad-dash', 'config.json');

/** An address without what comes after the server, and only of the web. */
export function addressOf(text: string): string {
  let url: URL;
  try {
    url = new URL(text);
  } catch {
    throw new Problem(`${text} is not an address, such as https://analytics.example.com.`);
  }
  if (!['http:', 'https:'].includes(url.protocol) || url.username !== '' || url.password !== '') {
    throw new Problem('The address begins with https:// and has no user.');
  }
  return (url.origin + url.pathname).replace(/\/+$/, '');
}

/** The variables come first, so that a pipeline never depends on a file. */
export async function access(): Promise<Access> {
  let saved: Partial<Access> = {};
  try {
    saved = JSON.parse(await readFile(file(), 'utf8')) as Partial<Access>;
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code !== 'ENOENT') {
      throw new Problem(`${file()} cannot be read. Run mad-dash login again.`);
    }
  }
  const { MAD_DASH_URL, MAD_DASH_API_KEY } = process.env;
  // The saved key is of the saved server. Another address needs its own.
  const url = MAD_DASH_URL === undefined ? saved.url : addressOf(MAD_DASH_URL);
  const key = MAD_DASH_API_KEY ?? (url === saved.url ? saved.key : undefined);
  if (url === undefined || key === undefined || key === '') {
    throw new Problem('Run mad-dash login, or set MAD_DASH_URL and MAD_DASH_API_KEY.');
  }
  return { url, key };
}

export async function save(value: Access): Promise<string> {
  await mkdir(dirname(file()), { recursive: true, mode: 0o700 });
  await writeFile(file(), `${JSON.stringify(value, null, 2)}\n`, { mode: 0o600 });
  await chmod(file(), 0o600); // it may be there already
  return file();
}
