import { strToU8, zipSync } from 'fflate';

// These are the same runnable and tested sources as the repository example.
const templates = import.meta.glob<string>(
  [
    '../../../../examples/customer-portal/*.{mjs,json,md,html}',
    '../../../../examples/customer-portal/src/*.{jsx,css}',
  ],
  { query: '?raw', import: 'default', eager: true },
);
const sdk = import.meta.glob<string>('../../../../packages/mad-dash-react/src/*.{ts,tsx}', {
  query: '?raw',
  import: 'default',
  eager: true,
});
import license from '../../../../examples/customer-portal/LICENSE?raw';

export function createPortalStarter(config: {
  baseUrl: string;
  dashboard: string;
  parameter: string;
  customers: [string, string];
  theme: { mode: 'light' | 'dark'; accent: string };
  locale: string;
}): Uint8Array {
  const files: Record<string, Uint8Array> = {};
  for (const [path, contents] of Object.entries(templates)) {
    const name = path.split('/customer-portal/')[1];
    files[name] = strToU8(
      name === 'vite.config.mjs'
        ? contents.replace('../../packages/mad-dash-react/src/index.ts', './sdk/index.ts')
        : contents,
    );
  }
  for (const [path, contents] of Object.entries(sdk))
    files[`sdk/${path.split('/').at(-1)}`] = strToU8(contents);
  files['config.json'] = strToU8(`${JSON.stringify(config, null, 2)}\n`);
  files['LICENSE'] = strToU8(license);
  files['.env.example'] = strToU8(
    '# Server only. Never prefix this with VITE_.\nMAD_DASH_API_TOKEN=REPLACE_WITH_EDITOR_OR_ADMIN_PAT\n',
  );
  files['.gitignore'] = strToU8('.env\nnode_modules/\ndist/\n');
  return zipSync(files);
}
