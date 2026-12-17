import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { homeUi } from '@mqtt-home/ui/vite'
import path from 'path'

// Tailwind 4 through its Vite plugin, not PostCSS: only then do the bundled
// Geist font files resolve. homeUi() puts the @mqtt-home/ui prepaint script
// (dark mode, Wall Display detection) first into <head>.
export default defineConfig({
  plugins: [react(), tailwindcss(), homeUi()],
  resolve: {
    alias: {
      "@": path.resolve(import.meta.dirname, "./src"),
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
  },
})
