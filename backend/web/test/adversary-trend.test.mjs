import assert from 'node:assert/strict';
import {mkdtempSync, readFileSync, rmSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {spawnSync} from 'node:child_process';
import {fileURLToPath, pathToFileURL} from 'node:url';
import {test} from 'node:test';

// 对抗页的两处「三态同形」：
//   1. 趋势表的「比上一轮」一格——读不懂的方向以前被 `trendArrows[direction] ?? '→'`
//      画成「打平」，同一行还报一个具体 delta，读起来就是「红蓝两边谁也没推进一步」；
//      下面那句人话总结也掉进「打平」那一支。
//   2. 导出 S 看板的「伪装报告数」一列——`String(asset.disguisedReports ?? 0)` 把缺字段
//      印成 0，而 0 是一个确定结论（这台机器一份伪装报告都没有），会被贴进 issue 当证据。
//
// 后端契约（adversary_history.go / adversary_survivability.go）：
//   · direction 只有 up / down / flat，**空字符串表示「没有可比的上一行」**——
//     那是后端明说的状态，不是省略；注释原文：「把它写成 flat 等于声称这一轮和上一轮一样」。
//   · disguisedReports 是 int，没有 omitempty；前端类型里却是 `?:number`，
//     所以「缺字段」必须能表达成未知。
//
// 断言先落在**渲染结果**上（TrendPanel 的真实 markup）与**导出文本**上，
// 再退回纯函数：只测纯函数而渲染忽略它，等于「仪表盘知道该沉默却照样喊」。

const webRoot = fileURLToPath(new URL('..', import.meta.url)).replace(/[\\/]+$/, '');
const sourcePath = fileURLToPath(new URL('../src/adversary.tsx', import.meta.url));
const source = readFileSync(sourcePath, 'utf8');

const entry = `
export * from './src/adversary.tsx';
import {createElement} from 'react';
import {renderToStaticMarkup} from 'react-dom/server';
import {TrendPanel} from './src/adversary.tsx';
export function renderTrend(points){
  return renderToStaticMarkup(createElement(TrendPanel, {points, loading: false}));
}
`;

let cached;

async function panel() {
  if (cached !== undefined) return cached;
  const dir = mkdtempSync(join(tmpdir(), 'sigmark-adversary-trend-'));
  const bundlePath = join(dir, 'panel.cjs');
  const script = `
import {build} from 'esbuild';
import {writeFileSync} from 'node:fs';
const built = await build({
  stdin: {contents: ${JSON.stringify(entry)}, resolveDir: ${JSON.stringify(webRoot)}, loader: 'tsx'},
  bundle: true, format: 'cjs', platform: 'node', write: false, jsx: 'automatic',
  target: 'es2022', loader: {'.css': 'empty'}, logLevel: 'silent',
});
writeFileSync(process.argv[1], built.outputFiles[0].text);
process.exit(0);
`;
  const child = spawnSync(process.execPath, ['--input-type=module', '-e', script, bundlePath],
    {cwd: webRoot, stdio: 'ignore', timeout: 180000});
  if (child.status !== 0) {
    rmSync(dir, {recursive: true, force: true});
    cached = null;
    return cached;
  }
  try {
    const mod = await import(pathToFileURL(bundlePath).href);
    cached = mod.default ?? mod;
  } catch {
    cached = null;
  } finally {
    rmSync(dir, {recursive: true, force: true});
  }
  return cached;
}

// 一天一行，字段照 adversaryTrendPoint 的 JSON 取。
const point = (overrides = {}) => ({
  day: '2026-12-09', reports: 3, disguised: 1, averageSurvivability: 0.4,
  weakestChannel: 'hardware.coreSet', direction: 'up', delta: 0.034, ...overrides,
});

// ---------------------------------------------------------------- 趋势那一格

test('读不懂的方向不许画成「打平」，也不许报 delta', async () => {
  const mod = await panel();
  if (!mod) {
    // 打包不可用（缺 esbuild / 子进程失败）时退回源码守卫，而不是静默通过。
    assert.doesNotMatch(source, /trendArrows/, '渲染不可用时也要能看出旧的回退箭头没回来');
    return;
  }

  // 正常：上一行没有可比对象（direction=''），这一行有方向有幅度。
  const compared = mod.renderTrend([point({direction: '', delta: null}), point()]);
  assert.match(compared, /data-trend-state="compared"/);
  assert.match(compared, /↑ \+3\.4 个百分点/);

  // 只有一行：后端明说「没有可比的上一轮」。
  const none = mod.renderTrend([point({direction: '', delta: null})]);
  assert.match(none, /data-trend-state="none"/);
  assert.match(none, /没有可比的上一轮/);

  // 读不懂的方向词：以前渲染成「→ 无从比较 / → +20 个百分点」。
  const unknown = mod.renderTrend([point({direction: '', delta: null}), point({direction: 'sideways', delta: 0.2})]);
  assert.match(unknown, /data-trend-state="unknown"/);
  assert.match(unknown, /方向未知/);
  assert.match(unknown, /后端返回「sideways」/);
  assert.doesNotMatch(unknown, /→/, '读不懂的方向不许画成打平的箭头');
  assert.doesNotMatch(unknown, /\+20 个百分点/, '读不懂的方向不许报具体 delta');
  assert.doesNotMatch(unknown, /打平/, '读不懂的方向不许说成打平');

  // 缺字段（旧/半截接口）：同样是未知，不是「没有可比的上一轮」。
  const missing = mod.renderTrend([point({direction: '', delta: null}), point({direction: undefined, delta: 0.2})]);
  assert.match(missing, /data-trend-state="unknown"/);
  assert.match(missing, /这一版接口没有给方向/);
  assert.doesNotMatch(missing, /没有可比的上一轮，/, '缺字段不许说成「没有可比的上一轮」');

  // 有方向没幅度：单独印箭头会被读成「+0」。
  const noDelta = mod.renderTrend([point({direction: '', delta: null}), point({direction: 'up', delta: null})]);
  assert.match(noDelta, /data-trend-state="unknown"/);
  assert.match(noDelta, /没有幅度/);
});

test('趋势的「人话总结」与那一格同口径', async () => {
  const mod = await panel();
  if (!mod) {
    assert.match(source, /trendComparison\(/, '渲染不可用时也要能看出文案来自 trendComparison');
    return;
  }
  const two = (latest) => [point({day: '2026-12-08', direction: '', delta: null}), point({day: '2026-12-09', ...latest})];

  assert.match(mod.trendSentence(two({direction: 'up', delta: 0.034})), /好：平均 S 从 40% 升到 40%/);
  assert.match(mod.trendSentence(two({direction: 'down', delta: -0.034})), /有通道被打通了/);
  assert.match(mod.trendSentence(two({direction: 'flat', delta: 0})), /打平/);

  // 读不懂的方向：以前掉到最后那句「打平：红蓝两边这一轮谁也没推进一步」。
  const unknown = mod.trendSentence(two({direction: 'sideways', delta: 0.2}));
  assert.match(unknown, /方向读不出来/);
  assert.doesNotMatch(unknown, /打平/, '读不懂的方向不许说成打平');

  const missing = mod.trendSentence(two({direction: undefined, delta: 0.2}));
  assert.match(missing, /这一版接口没有给方向/);
  assert.doesNotMatch(missing, /打平/);

  // 空字符串仍然是「上一轮算不出平均 S」那一句（后端明说的状态）。
  assert.match(mod.trendSentence(two({direction: '', delta: null})), /不能算变好还是变差/);
});

// ---------------------------------------------------------------- §1738 盲测集状态

test('盲测集清单没读到的那一天：不可比、带徽标、句子说对原因', async () => {
  const mod = await panel();
  if (!mod) {
    assert.match(source, /blindSetStatus/, '渲染不可用时也要能看出状态字段没被丢掉');
    return;
  }
  const healthy = point({day: '2026-12-13', direction: '', delta: null});
  const flaky = point({day: '2026-12-14', direction: '', delta: null, blindSetStatus: 'unavailable'});
  const back = point({day: '2026-12-15', direction: '', delta: null});

  // 当天不可比：那一格的文案说「清单没读到」，不是「没有可比的上一轮」。
  // 按行切再断言：第一行（healthy）本来就没有上一轮，整张面板里
  // 「没有可比的上一轮」是它的合法文案，只有 12-14 那一行不该说这句。
  const cell = mod.renderTrend([healthy, flaky]);
  const rows = cell.split('<tr');
  assert.match(rows[3], /盲测集清单没读到，不可比/);
  assert.doesNotMatch(rows[3], /没有可比的上一轮/, '换总体的那一天不许说成「没有可比的上一轮」');
  // 徽标跟着行走：unavailable 的行印出来，healthy 的行不印。
  assert.match(rows[3], /清单没读到/);
  assert.doesNotMatch(rows[2], /清单没读到/, '总体没换过的行不许挂徽标');

  // 跨过不可比那一天的第一行：上一轮清单没读到 → 句子说上一轮的原因。
  const sentence = mod.trendSentence([healthy, flaky, back]);
  assert.match(sentence, /上一轮（2026-12-14）盲测集清单没读到/);
  assert.doesNotMatch(sentence, /打平/, '换总体的第一天不许说成打平');

  // 最新一行自己不可比：句子先说这一句，不落到方向判断。
  const own = mod.trendSentence([healthy, flaky]);
  assert.match(own, /这一轮（2026-12-14）盲测集清单没读到/);
  assert.doesNotMatch(own, /打平/);

  // 缺字段（这一列存在之前的行）：总体没换过，照旧走「没有可比的上一轮」。
  const legacy = mod.trendSentence([point({day: '2026-12-12', direction: '', delta: null}),
    point({day: '2026-12-13', direction: '', delta: null})]);
  assert.match(legacy, /不能算变好还是变差/);
});

// ---------------------------------------------------------------- 导出

const asset = (overrides = {}) => ({
  assetId: '1891f976-0000-4000-8000-000000000001',
  reports: 3, identities: ['Pixel 6|oriole'], coreSets: ['0xd05+0xd0b+0xd44'],
  latest: {status: 'disguised', channels: [], survivability: 0.5, evaluated: 4, agree: 2, conflicts: 2},
  blindSet: false, verdictText: '伪装没守住：2 条独立通道与声明冲突',
  worstSurvivability: 0.2, meanSurvivability: 0.4, disguisedReports: 2,
  ...overrides,
});

test('导出：伪装报告数缺字段不许印 0', async () => {
  const mod = await panel();
  if (!mod) {
    assert.doesNotMatch(source, /disguisedReports\?\?0/, '渲染不可用时也要能看出旧的 `??0` 没回来');
    return;
  }

  // 正常：后端给了数就照印。
  const normal = mod.survivabilityMarkdown(null, [asset()]);
  assert.match(normal, /\| 3 \| 2 \|/);

  // null：后端明确说没有这个数。
  const nullValue = mod.survivabilityMarkdown(null, [asset({disguisedReports: null})]);
  assert.match(nullValue, /未知/);
  assert.doesNotMatch(nullValue, /\| 0 \|/, 'null 不许印成 0 份伪装报告');
  assert.match(nullValue, /台是未知/);

  // 缺字段（旧/半截接口）：同样不许印 0。
  const {disguisedReports, ...legacyAsset} = asset();
  const missing = mod.survivabilityMarkdown(null, [legacyAsset]);
  assert.match(missing, /未知/);
  assert.doesNotMatch(missing, /\| 0 \|/, '缺字段不许印成 0 份伪装报告');
  assert.match(missing, /不是 0/);

  // 全部都有数时不多嘴：恒出现的补语会被读成装饰。
  assert.doesNotMatch(normal, /台是未知/);
});

// ---------------------------------------------------------------- 源码守卫

test('adversary.tsx 里不许再出现那两处旧写法', () => {
  // 回退箭头表：一张 up/down/flat 的 map + 默认值，把任何读不懂的方向画成打平。
  assert.doesNotMatch(source, /trendArrows/, '旧的箭头表又回来了');
  // 缺字段印 0：`String(asset.disguisedReports ?? 0)`。
  assert.doesNotMatch(source, /disguisedReports\s*\?\?\s*0/, '缺字段又被印成 0 了');
  // 正方向：两处都必须走 unknown-states.mjs，否则上面几条可以靠删掉整行蒙过去。
  assert.match(source, /trendComparison\(/);
  assert.match(source, /disguisedReportsText\(/);
});

// ---------------------------------------------------------------- 时代边界

test('报告数裁掉一半以上时渲染时代边界注记', async () => {
  const mod = await panel();
  if (!mod) {
    assert.match(source, /trendEraNotes/, '渲染不可用时退回源码守卫');
    return;
  }
  const notes = mod.trendEraNotes([
    point({day: '2026-12-07', reports: 65}),
    point({day: '2026-12-08', reports: 4}),
    point({day: '2026-12-09', reports: 12}),
  ]);
  assert.equal(notes.length, 1);
  assert.match(notes[0], /2026-12-08/);
  assert.match(notes[0], /65→4/);

  // 平滑增长不是时代边界；单日翻倍再回落一半才算。
  assert.deepEqual(mod.trendEraNotes([
    point({day: '2026-12-01', reports: 10}),
    point({day: '2026-12-02', reports: 12}),
  ]), []);

  // 渲染：注记在面板上，不是只算不画。
  const html = mod.renderTrend([
    point({day: '2026-12-07', reports: 65}),
    point({day: '2026-12-08', reports: 4}),
  ]);
  assert.match(html, /时代边界/);
  assert.match(html, /65→4/);

  // 反向：没有边界时不许渲染注记行。
  const smooth = mod.renderTrend([
    point({day: '2026-12-01', reports: 10}),
    point({day: '2026-12-02', reports: 12}),
  ]);
  assert.doesNotMatch(smooth, /时代边界/);
});
