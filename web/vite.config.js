import vue from '@vitejs/plugin-vue';
import { defineConfig } from 'vite';

export default defineConfig({
  base: './',
  plugins: [vue({ features: { optionsAPI: false } })],
  // MapLibre starts a module worker.
  worker: { format: 'es' },
  build: {
    // The CSP allows no inline code and only images from data: URIs.
    assetsInlineLimit: 0,
    modulePreload: { polyfill: false },
  },
});
