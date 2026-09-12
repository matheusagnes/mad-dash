import { describe, expect, it } from 'vitest';
import { strFromU8, unzipSync } from 'fflate';
import { createPortalStarter } from './starter';

describe('portable customer portal starter', () => {
  it('ships the runnable source and SDK with configuration as data and no embedded PAT', () => {
    const config = {
      baseUrl: 'https://dash.example.test',
      dashboard: 'dashboard',
      parameter: 'customer',
      customers: ['A', 'B"; alert(1)'] as [string, string],
      theme: { mode: 'dark' as const, accent: '#2563eb' },
      locale: 'en',
    };
    const files = unzipSync(createPortalStarter(config));
    expect(JSON.parse(strFromU8(files['config.json']))).toEqual(config);
    for (const name of [
      'server.mjs',
      'broker.mjs',
      'src/App.jsx',
      'sdk/index.ts',
      'sdk/MadDashDashboard.tsx',
      'LICENSE',
      '.env.example',
      'package-lock.json',
    ])
      expect(files[name], name).toBeDefined();
    expect(strFromU8(files['vite.config.mjs'])).toContain('./sdk/index.ts');
    expect(strFromU8(files['vite.config.mjs'])).not.toContain('../../packages/');
    expect(strFromU8(files['.env.example'])).toContain('MAD_DASH_API_TOKEN=REPLACE_');
    expect(Object.keys(files)).not.toContain('.env');
  });
});
