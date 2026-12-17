// Child process for firmware-channels.test.mjs: bundle the real panels, render one to
// static HTML, write it out. Rendering runs here (not inside the test runner) because
// importing an esbuild bundle in the same process keeps `node --test` from exiting.
//
// Usage: node test/render-harness.mjs <request.json> <out.html>
//   request: {component:'ScorePanel'|'ReaderParameters', props:{...}}
import {readFileSync, writeFileSync, unlinkSync} from 'node:fs';
import {fileURLToPath, pathToFileURL} from 'node:url';
import {build} from 'esbuild';
import {RENDER_CRASH} from './render-crash.mjs';

const [requestPath, outPath] = process.argv.slice(2);
if (!requestPath || !outPath) throw Error('usage: node test/render-harness.mjs <request.json> <out.html>');

const webRoot = fileURLToPath(new URL('..', import.meta.url));

// The entry imports the panels exactly as the app does, so the assertions run against
// the shipped markup rather than a copy of it.
const entry = `
import {createElement} from 'react';
import {renderToStaticMarkup} from 'react-dom/server.browser';
import {ScorePanel} from './src/score-panel.tsx';
import {ReaderParameters} from './src/reader-parameters.tsx';
import {HonestBaselinePanel, AccuracyPanel} from './src/honest-baseline.tsx';
import {TruthLabeller} from './src/truth-labeller.tsx';
import {CounterfactualPanel, CounterfactualResult} from './src/counterfactual-panel.tsx';
import {CounterfactualRankPanel, CounterfactualRankView} from './src/counterfactual-rank-panel.tsx';
import {BlindspotPanel, BlindspotView} from './src/blindspot-panel.tsx';
import {RomArtifactPanel} from './src/rom-artifact-panel.tsx';
import {ProfileLabelCard} from './src/device-profile.tsx';
export function render(name, props){
  const C = name === 'ScorePanel' ? ScorePanel
    : name === 'ReaderParameters' ? ReaderParameters
    : name === 'HonestBaselinePanel' ? HonestBaselinePanel
    : name === 'AccuracyPanel' ? AccuracyPanel
    : name === 'TruthLabeller' ? TruthLabeller
    : name === 'CounterfactualPanel' ? CounterfactualPanel
    : name === 'CounterfactualResult' ? CounterfactualResult
    : name === 'CounterfactualRankPanel' ? CounterfactualRankPanel
    : name === 'CounterfactualRankView' ? CounterfactualRankView
    : name === 'BlindspotPanel' ? BlindspotPanel
    : name === 'BlindspotView' ? BlindspotView
    : name === 'RomArtifactPanel' ? RomArtifactPanel
    : name === 'ProfileLabelCard' ? ProfileLabelCard
    : null;
  if (!C) throw Error('unknown component: ' + name);
  return renderToStaticMarkup(createElement(C, props));
}
`;

const built = await build({
  stdin: {contents: entry, resolveDir: webRoot, loader: 'tsx'},
  bundle: true, format: 'esm', platform: 'node', write: false, jsx: 'automatic',
  target: 'es2022', loader: {'.css': 'empty'}, logLevel: 'silent',
}).catch(err => {
  // 打包都跑不起来 = 环境里没有 esbuild：退出码 3，父进程把它当「跳过」。
  // 这与「组件自己炸了」必须分开：后者是红的测试，不是环境问题。
  console.error('esbuild unavailable:', err && err.message);
  process.exit(3);
});

const bundlePath = outPath + '.bundle.mjs';
writeFileSync(bundlePath, built.outputFiles[0].text);
try {
  const mod = await import(pathToFileURL(bundlePath).href);
  const request = JSON.parse(readFileSync(requestPath, 'utf8'));
  writeFileSync(outPath, mod.render(request.component, request.props));
} catch (err) {
  // 组件在渲染中抛了（例如拿 undefined 去读 .length）：把栈写出来并**保留退出码 0**，
  // 交给父进程判成失败。以前这里是个空文件 / 非零退出，父进程一律当「没有 esbuild」
  // 跳过——于是「老响应把面板打白屏」这种回归会以「跳过」收场，永远没人看见。
  writeFileSync(outPath, RENDER_CRASH + String((err && err.stack) || err));
} finally {
  try { unlinkSync(bundlePath); } catch {}
}
// esbuild keeps a service process alive; exit explicitly so the parent is not left
// waiting for a child that has already written its output.
process.exit(0);
