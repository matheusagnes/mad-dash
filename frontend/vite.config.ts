import { build, defineConfig, type Plugin } from 'vite';
import react from '@vitejs/plugin-react';
import path from 'node:path';

/**
 * Dev-server rewrite for public dashboard links.
 *
 * A link is `/p/{token}`, a path the dev server knows nothing about — it
 * would 404 before React ever boots. Serving public.html for anything under
 * /p/ (and leaving the URL alone, so main.tsx can still read the token out of
 * location.pathname) is what the server does in production (backend/studio).
 */
function publicLinkRewrite(): Plugin {
  return {
    name: 'md-public-link-rewrite',
    configureServer(server) {
      server.middlewares.use((req, _res, next) => {
        if (req.url && /^\/p\/[^/?#]+/.test(req.url)) req.url = '/public.html';
        next();
      });
    },
  };
}

/**
 * /embed.js, the element that a page of a customer loads with one script tag. It is one file
 * with a name that never changes, so it is built apart from the pages.
 */
function embedElement(): Plugin {
  const code = async () => {
    const built = await build({
      configFile: false,
      logLevel: 'warn',
      build: {
        write: false,
        target: 'es2022',
        lib: {
          entry: path.resolve(import.meta.dirname, 'src/element/mad-dash.ts'),
          formats: ['iife'],
          name: 'MadDash',
        },
      },
    });
    const [first] = Array.isArray(built) ? built : [built];
    if (!first || !('output' in first)) throw new Error('The element was not built.');
    return first.output[0].code;
  };
  return {
    name: 'md-embed-element',
    configureServer(server) {
      server.middlewares.use('/embed.js', (_req, res, next) => {
        code().then((text) => {
          res.setHeader('Content-Type', 'text/javascript');
          res.end(text);
        }, next);
      });
    },
    async generateBundle() {
      this.emitFile({ type: 'asset', fileName: 'embed.js', source: await code() });
    },
  };
}

/** The frame where the code of a card runs, closed in development as the server closes it. */
function closedFrame(): Plugin {
  const policy =
    "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; " +
    "base-uri 'none'; form-action 'none'";
  const code =
    '; img-src data: blob:; font-src data:; media-src data: blob:; ' +
    "require-trusted-types-for 'script'; trusted-types default";
  return {
    name: 'md-closed-frame',
    configureServer(server) {
      server.middlewares.use('/frame.html', (req, res, next) => {
        const own = `${req.headers.host}/code.html`;
        res.setHeader('Content-Security-Policy', `${policy}; frame-src ${own}`);
        next();
      });
      server.middlewares.use('/code.html', (_req, res, next) => {
        res.setHeader('Content-Security-Policy', policy + code);
        next();
      });
    },
  };
}

export default defineConfig({
  plugins: [react(), publicLinkRewrite(), closedFrame(), embedElement()],
  resolve: {
    dedupe: ['react', 'react-dom'],
    alias: {
      '@': path.resolve(import.meta.dirname, './src'),
      '@mad-dash/react': path.resolve(
        import.meta.dirname,
        '../packages/mad-dash-react/src/index.ts',
      ),
    },
  },
  // react-grid-layout embeds react-draggable, whose log() reads
  // process.env.DRAGGABLE_DEBUG directly — without this define the drag
  // mousedown throws "process is not defined" and drag/resize die silently.
  define: {
    'process.env.DRAGGABLE_DEBUG': 'false',
  },
  optimizeDeps: {
    // The define above does NOT reach the dev-server dep pre-bundle — it must
    // be repeated in the optimizer's esbuild (same reason: react-draggable).
    esbuildOptions: {
      define: {
        'process.env.DRAGGABLE_DEBUG': 'false',
      },
    },
  },
  build: {
    // The policy of the server takes fonts from files only.
    assetsInlineLimit: (file) => (/\.(woff2?|ttf)$/.test(file) ? false : undefined),
    // Multi-page build: the studio SPA (index.html), its pages for a person inside of
    // another system (inside.html) and the two standalone read-only entries
    // (embed.html for the iframe, public.html for /p/{token} links) build as
    // separate Rollup entries so neither of these two pulls the studio module
    // graph into its chunk. Once rollupOptions.input is set the root
    // index.html must be listed explicitly or Vite stops emitting it.
    rollupOptions: {
      input: {
        main: path.resolve(import.meta.dirname, 'index.html'),
        embed: path.resolve(import.meta.dirname, 'embed.html'),
        inside: path.resolve(import.meta.dirname, 'inside.html'),
        public: path.resolve(import.meta.dirname, 'public.html'),
      },
      output: {
        manualChunks(id: string) {
          if (!id.includes('node_modules')) return undefined;
          // echarts (and its renderer zrender) is by far the largest dep —
          // keep it out of the shared vendor chunk so routes that never
          // render a chart never download it.
          if (id.includes('echarts') || id.includes('zrender')) return 'echarts';
          // Everything else: let the bundler split per entry usage. A blanket
          // 'vendor' chunk would be SHARED by every HTML entry, dragging the
          // whole studio dep graph (react-grid-layout, monaco, radix,
          // router, TanStack…) into the embed iframe and the public page,
          // which only need react-dom/zustand/i18next (+fflate for the
          // embed's XLSX export; the public page has no export at all).
          return undefined;
        },
      },
    },
  },
  server: {
    fs: {
      allow: [
        import.meta.dirname,
        path.resolve(import.meta.dirname, '../packages/mad-dash-react/src'),
        path.resolve(import.meta.dirname, '../examples/customer-portal'),
      ],
    },
    port: 7410,
    proxy: {
      // SAME-ORIGIN IN DEV, ON PURPOSE. The studio, the embed iframe and the
      // /p/{token} public page all fetch relative `/api/...` URLs, so the dev
      // server has to be the one origin that answers both the HTML and the
      // API — exactly like production. Handing the SPA a cross-origin
      // VITE_API_URL instead would kill the public-link channel outright: it
      // deliberately answers without CORS headers.
      //
      // MD_API_PROXY_TARGET points this at whichever port the API is on —
      // `./dev.sh` sets it to the port it just started.
      '/api': {
        target: process.env.MD_API_PROXY_TARGET || 'http://localhost:8000',
        changeOrigin: true,
      },
    },
  },
});
