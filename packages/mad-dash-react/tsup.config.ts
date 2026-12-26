import { defineConfig } from 'tsup';

export default defineConfig({
  entry: ['src/index.ts', 'src/testing.tsx'],
  format: ['esm', 'cjs'],
  dts: true,
  sourcemap: true,
  clean: true,
  // For a framework that renders on the server, as Next.js. Another pass of rollup (`treeshake`)
  // would take it away.
  banner: { js: "'use client';" },
  target: 'es2020',
  // React stays external — it is a peer dependency, never bundled.
  external: ['react', 'react-dom'],
  outExtension: ({ format }) => ({ js: format === 'cjs' ? '.cjs' : '.js' }),
});
