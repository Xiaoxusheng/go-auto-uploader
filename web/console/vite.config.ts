import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { fileURLToPath, URL } from 'node:url'

// Go 通过 embed 直接嵌入版本化产物，使用相对导入，部署机器无需 Node 或公网 CDN。
export default defineConfig({
  base: './',
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  plugins: [react(), tailwindcss()],
  build: {
    target: 'es2020',
    outDir: '../vendor/console',
    emptyOutDir: true,
    rollupOptions: {
      input: 'src/main.tsx',
      output: {
        entryFileNames: 'console-[hash].js',
        chunkFileNames: 'chunk-[hash].js',
        assetFileNames: 'console-[hash][extname]',
      },
    },
  },
})
