import {defineConfig} from 'vite';
import tailwindcss from '@tailwindcss/vite';

export default defineConfig({
  plugins: [tailwindcss()],
  build: {
    rollupOptions: {
      output: {
        // 目标：首屏不再拉全部页面。改之前所有 section 挤在一个包里（约 597 KB，gzip 192 KB），
        // 打开报告档案也要为「硬件簇」「对抗攻防」这些一次没点过的页面付下载和解析成本。
        // 这里只把 react / react-dom 这类几乎每个页面都要、且很少变动的框架代码放进 vendor：
        // 它一旦和业务代码分开，业务改动就不会让浏览器的框架缓存失效。
        // 业务模块一律交给 main.tsx 的动态导入自动分包——手工把它们捆成大包，等于改一个页面
        // 就让整包 hash 变化，既省不到流量，也丢掉了按 section 增量下载的意义。
        manualChunks(id) {
          if (/[\\/]node_modules[\\/](?:react|react-dom|scheduler)[\\/]/.test(id)) return 'vendor';
          return undefined;
        },
      },
    },
  },
});
