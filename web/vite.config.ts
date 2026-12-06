import { defineConfig } from 'vitest/config';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import { badgeVars } from './src/preview/badges';

// The Go server for `npm run dev` (see `make dev`): API calls go there, the UI comes from Vite.
const backend = process.env.LOCAL_REVIEW_BACKEND ?? 'http://127.0.0.1:7400';

export default defineConfig({
  plugins: [svelte()],
  // The comment badges' colours, for the UI and the annotation script alike (see the module).
  define: { __BADGE_VARS__: JSON.stringify(badgeVars()) },
  // Assets live at a fixed /assets/ path, so the page works at /w/<id>/ and /w/<id> alike.
  base: '/',
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    target: 'es2022',
    // Stable names: dist/ is committed, and the server sends no-store anyway. The annotation script
    // of the HTML preview is built on its own; the preview server puts it into each page.
    rollupOptions: {
      input: { index: 'index.html', annotate: 'src/preview/annotate.ts' },
      output: {
        entryFileNames: (chunk) => (chunk.name === 'annotate' ? 'assets/annotate.js' : 'assets/app.js'),
        chunkFileNames: 'assets/[name].js',
        assetFileNames: 'assets/[name][extname]',
      },
    },
    chunkSizeWarningLimit: 2000,
  },
  server: {
    port: 5173,
    strictPort: true,
    proxy: {
      '/api': { target: backend, changeOrigin: true },
      '^/w/[^/]+/api/': { target: backend, changeOrigin: true },
    },
  },
  test: {
    include: ['tests/**/*.test.ts'],
    environment: 'node',
  },
});
