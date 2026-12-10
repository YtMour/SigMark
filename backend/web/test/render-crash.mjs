// 渲染崩溃哨兵：render-harness.mjs 在组件抛异常时把它写到输出文件的开头，
// render-panel.mjs 看到它就抛错（测试红），而不是把崩溃当成「没有 esbuild」跳过。
//
// 单独一个模块是为了让两侧用同一个字符串：写两遍字面量，早晚会漂成两个。
export const RENDER_CRASH = 'RENDER-CRASH: ';