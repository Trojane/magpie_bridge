import { defineConfig } from 'vite'
import type { Plugin } from 'vite'
import vue from '@vitejs/plugin-vue'
import { readdir, readFile, writeFile, stat } from 'node:fs/promises'
import { join } from 'node:path'
import { gzipSync } from 'node:zlib'

// 预压缩：构建完成后对 dist/assets 下的 .js / .css 各生成一份 .gz（level 9）。
// 后端在静态文件服务时优先返回同名 .gz（Content-Encoding: gzip），
// 首屏因此少一次运行时压缩，弱 CPU 的 NAS 上差别明显。
// 小于 1KB 的文件压了也省不了多少，跳过。
function precompressAssets(): Plugin {
  return {
    name: 'magpie-console-precompress',
    apply: 'build',
    async closeBundle() {
      const assetsDir = join(process.cwd(), 'dist', 'assets')
      let names: string[]
      try {
        names = await readdir(assetsDir)
      } catch {
        return
      }
      for (const name of names) {
        if (!name.endsWith('.js') && !name.endsWith('.css')) continue
        const file = join(assetsDir, name)
        try {
          const info = await stat(file)
          if (info.size < 1024) continue
          const buf = await readFile(file)
          await writeFile(file + '.gz', gzipSync(buf, { level: 9 }))
        } catch {
          /* 单个文件失败不影响构建 */
        }
      }
    }
  }
}

export default defineConfig({
  // 运行时由后端注入 <base href>：构建产物里的资源引用必须是相对路径。
  base: './',
  publicDir: 'src/public',
  plugins: [vue(), precompressAssets()],
  resolve: {
    alias: {
      '@': new URL('./src', import.meta.url).pathname.replace(/^\/([A-Za-z]:)/, '$1')
    }
  },
  build: {
    outDir: 'dist',
    assetsDir: 'assets',
    sourcemap: false,
    chunkSizeWarningLimit: 900
  },
  server: {
    port: 5273,
    proxy: {
      // 本地开发：/api 与 /health 转到本机跑着的控制台后端
      '/api': 'http://127.0.0.1:8100',
      '/health': 'http://127.0.0.1:8100'
    }
  }
})
