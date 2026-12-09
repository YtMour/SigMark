import {test} from 'node:test';
import assert from 'node:assert/strict';
import {mkdtempSync, readdirSync, readFileSync, rmSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {spawnSync} from 'node:child_process';
import {fileURLToPath, pathToFileURL} from 'node:url';
import {
  blindSetClaim, blindSetCountHint, blindSetScopeRule, blindSetWarning, unreadableSentence,
} from '../src/adversary-blind-set.mjs';

// 盲测集口径：屏幕上那几句「已剔除 / 只打分不调参」必须跟着后端的 blindSetStatus 走。
//
// ## 钉的是什么
//
// 后端读不到盲测集清单时，会把保留样本算进报告计数与平均 S，并发
// `blindSetStatus: "unavailable"` + 改口的 note（adversary_survivability*.go）。
// 控制台以前硬编码「（已剔除盲测集）」和「只打分，不调参」：
// 在有错的那一版里，这两句都是**假话**，而且是把「不知道」读成「没有」——
// 缺陷总账「数据误导专项审计 · 路二」记的就是这一处。
//
// ## 三种 payload，三条断言
//
//   · excluded（读到了）→ 原话保留：已剔除盲测集；
//   · unavailable（没读到）→ 改口：包含保留样本、不可与前几轮对比；
//   · 字段缺失（旧后端）→ 也是原话，但**不是**因为「读到了」，而是因为这个字段还不存在：
//     凭空吓人会让升级前每一次本来正常的看板都变得可疑。
//
// 另外 unreadableReports > 0 时点名「另有 N 份读不懂」：
// 「没读懂」与「没采集」不是一件事，混成一句等于把分母缩小说成样本本来就这么少。
//
// 断言一律先从**渲染结果**上取（FleetMetrics 的真实 markup）与**导出文件**上取
// （survivabilityMarkdown 的真实文本），再退回纯函数：只测纯函数而渲染忽略它，
// 等于「仪表盘知道该沉默却照样喊」——honest-baseline 那条测试就是被这种形状咬过。

const webRoot = fileURLToPath(new URL('..', import.meta.url)).replace(/[\\/]+$/, '');
const srcDir = fileURLToPath(new URL('../src', import.meta.url));

// 源码守卫读的是**一族文件**（adversary*.tsx），不写死 adversary.tsx：
// 这一页以后拆成几个文件时，写死名字的守卫要么静默变窄、要么直接变红
// （Go 侧元守卫 TestNoTestPinsASingleSourceFile 专门拦这件事）。
const source = readdirSync(srcDir)
  .filter((name) => name.startsWith('adversary') && name.endsWith('.tsx'))
  .sort()
  .map((name) => readFileSync(join(srcDir, name), 'utf8'))
  .join('\n');
assert.ok(source.includes('AdversaryPage'), '没读到对抗页的源码：一族文件枚举空了');

// ---------------------------------------------------------------- fixtures

// payload 的骨架照后端 surviveFleet 的 JSON 字段取（adversary_survivability.go）。
const fleetFixture = (overrides = {}) => ({
  version: 'sigmark-survivability/1',
  reports: 4, assets: 2, disguised: 2, consistent: 1, insufficient: 1,
  blindSetAssets: 1, averageSurvivability: 0.42,
  weakestChannel: 'hardware.coreSet', gaps: ['tee.deviceId'],
  note: 'S = 一致通道 / (一致 + 冲突)。…',
  blindSetStatus: 'excluded',
  unreadableReports: 0,
  ...overrides,
});

// 旧后端：这一版压根没有 blindSetStatus / unreadableReports 两个字段。
const legacyFleet = () => {
  const {blindSetStatus, unreadableReports, ...rest} = fleetFixture();
  return rest;
};

// ---------------------------------------------------------------- bundling

// 把真实的 adversary.tsx 打成 cjs，在子进程里跑 esbuild（在 node --test 进程里
// import 一个 esbuild bundle 会让 runner 退不出去），再把模块拿回来。
// 渲染也在 bundle 里做：hooks 与 renderToStaticMarkup 必须来自同一份 React。
const entry = `
export * from './src/adversary.tsx';
import {createElement} from 'react';
import {renderToStaticMarkup} from 'react-dom/server';
import {FleetMetrics} from './src/adversary.tsx';
export function renderFleet(fleet){
  return renderToStaticMarkup(createElement(FleetMetrics, {fleet}));
}
`;

let cached;

async function panel() {
  if (cached !== undefined) return cached;
  const dir = mkdtempSync(join(tmpdir(), 'sigmark-adversary-'));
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

// ---------------------------------------------------------------- 纯函数

test('平均 S 旁边那句：excluded / unavailable / 字段缺失，三种 payload 三种口径', () => {
  const excluded = blindSetClaim('excluded');
  const unavailable = blindSetClaim('unavailable');
  const legacy = blindSetClaim(undefined);

  assert.equal(excluded, '已剔除盲测集', 'excluded 必须保留原话');
  assert.equal(legacy, '已剔除盲测集', '字段缺失＝旧后端，不是读失败，不许凭空吓人');
  assert.equal(unavailable, '盲测集未读到：这里的平均 S 包含保留样本，不可与前几轮对比');

  // 三种 payload 必须真的分到两句话上，而不是三种都落到同一句：
  assert.notEqual(unavailable, excluded);
  // 这一条是缺陷本身：读失败时还说「已剔除」，就是那句在有错的那一版里为假的话。
  assert.doesNotMatch(unavailable, /已剔除/, '读失败时不许再声称已剔除盲测集');
  // 「包含保留样本」与「不可与前几轮对比」两件事必须都在：
  // 只说前者会让人以为样本变多了，只说后者会让人以为只是结论保守。
  assert.match(unavailable, /包含保留样本/);
  assert.match(unavailable, /不可与前几轮对比/);

  // null / 空串是旧后端或「字段写出来了但是空的」，同样退回原话。
  for (const missing of [null, '', undefined]) {
    assert.equal(blindSetClaim(missing), '已剔除盲测集', `status=${String(missing)} 应退回原话`);
    assert.equal(blindSetWarning(missing), false, `status=${String(missing)} 不该触发警告口径`);
  }
  assert.equal(blindSetWarning('unavailable'), true);
  assert.equal(blindSetWarning('excluded'), false);
});

test('读失败要同时改口三处：计数卡不许把「不知道」说成 0，纪律句不许再说「不计入平均」', () => {
  // 计数卡：读失败时 blindSetAssets 恒为 0（后端测试里那条「假零」），
  // 而原来的注解「只打分，不调参」会让这个 0 看起来是有意义的。
  assert.equal(blindSetCountHint('excluded'), '只打分，不调参');
  assert.equal(blindSetCountHint(undefined), '只打分，不调参');
  const countHint = blindSetCountHint('unavailable');
  assert.match(countHint, /未读到清单/);
  assert.match(countHint, /不知道哪些设备是保留样本/);
  assert.doesNotMatch(countHint, /只打分，不调参/);

  // 纪律句：页头与导出表头里的那句「计入行数但不计入平均」在读失败时也是假的。
  assert.match(blindSetScopeRule('excluded'), /计入行数但不计入平均/);
  assert.match(blindSetScopeRule(undefined), /计入行数但不计入平均/);
  const scope = blindSetScopeRule('unavailable');
  assert.doesNotMatch(scope, /不计入平均/, '读失败时不许再说「不计入平均」');
  assert.match(scope, /把保留样本也算了进去/);
  assert.match(scope, /不能与前几轮对比/);
});

test('读不懂的报告要点名，而不是从分母里静静消失', () => {
  assert.equal(unreadableSentence(3), '另有 3 份读不懂——不是没采集，是我们没读懂');
  // 0 / 缺失 / 非数字：一个字都不加——恒出现的补语会被读成装饰。
  for (const quiet of [0, -1, undefined, null, '', 'abc']) {
    assert.equal(unreadableSentence(quiet), '', `count=${String(quiet)} 不该多嘴`);
  }
  // 后端把数字写成字符串也要认（JSON 里出现过 3 与 "3" 两种）。
  assert.match(unreadableSentence('2'), /另有 2 份读不懂/);
  assert.match(unreadableSentence(3), /不是没采集，是我们没读懂/);
});

// ---------------------------------------------------------------- 渲染

test('屏幕上的平均 S 口径跟着 payload 走（渲染真实 markup）', async () => {
  const mod = await panel();
  if (!mod) {
    // 打包不可用（缺 esbuild / 子进程失败）时退回源码断言，而不是静默通过。
    assert.match(source, /blindSetClaim\(/, '渲染不可用时也要能看出文案来自 blindSetClaim');
    return;
  }

  const excluded = mod.renderFleet(fleetFixture({blindSetStatus: 'excluded'}));
  assert.match(excluded, /已剔除盲测集/, 'excluded：原话要出现在屏幕上');
  assert.doesNotMatch(excluded, /不可与前几轮对比/);

  const unavailable = mod.renderFleet(fleetFixture({blindSetStatus: 'unavailable', blindSetAssets: 7}));
  assert.match(unavailable, /盲测集未读到：这里的平均 S 包含保留样本，不可与前几轮对比/);
  // 反向：有错的那一版里，屏幕上偏偏印着这句。
  assert.doesNotMatch(unavailable, /已剔除盲测集/, '读失败时屏幕上不许出现「已剔除盲测集」');
  // 计数卡：读失败时后端给的是 0（清单是空的），但那个数不可知——屏幕上必须是「未知」，
  // 不是 7、也不是 0。这一条是「读失败不许显示成正常没有」的直接断言。
  assert.doesNotMatch(unavailable, /<strong>7<\/strong>/, '读失败时不许把后端折叠出的假计数印出来');
  assert.doesNotMatch(unavailable, /<strong>0<\/strong>/, '读失败时不许把 0 当成「没有保留样本」');
  assert.match(unavailable, /不知道哪些设备是保留样本/);
  assert.doesNotMatch(unavailable, /只打分，不调参/);

  const legacy = mod.renderFleet(legacyFleet());
  assert.match(legacy, /已剔除盲测集/, '字段缺失：保持原来那句');
  assert.doesNotMatch(legacy, /不可与前几轮对比/, '字段缺失不是读失败，不许凭空吓人');

  // 还没有数据（首屏）时不给口径：连数字都没有，先别替后端承诺剔除了什么。
  const empty = mod.renderFleet(null);
  assert.doesNotMatch(empty, /已剔除盲测集/);
  assert.doesNotMatch(empty, /不可与前几轮对比/);
});

test('读不懂的份数要出现在屏幕上，没读到的那一版要出现 note 之外的这句', async () => {
  const mod = await panel();
  if (!mod) {
    assert.match(source, /unreadableSentence\(/, '渲染不可用时也要能看出文案来自 unreadableSentence');
    return;
  }
  const html = mod.renderFleet(fleetFixture({unreadableReports: 3}));
  assert.match(html, /另有 3 份读不懂——不是没采集，是我们没读懂/);
  // 没有读不懂的报告时不多嘴。
  assert.doesNotMatch(mod.renderFleet(fleetFixture({unreadableReports: 0})), /读不懂/);
  assert.doesNotMatch(mod.renderFleet(legacyFleet()), /读不懂/);
});

// ---------------------------------------------------------------- 导出文件

test('Markdown 导出的口径与平均 S 也要跟着 payload 走', async () => {
  const mod = await panel();
  if (!mod) {
    assert.match(source, /'- 平均 S（'\+blindSetClaim/, '渲染不可用时退回源码断言');
    return;
  }
  const markdown = (fleet) => mod.survivabilityMarkdown(fleet, []);

  const excluded = markdown(fleetFixture({blindSetStatus: 'excluded'}));
  assert.match(excluded, /- 平均 S（已剔除盲测集）：42%/);
  assert.match(excluded, /计入行数但不计入平均/);
  assert.doesNotMatch(excluded, /不可与前几轮对比/);

  const unavailable = markdown(fleetFixture({blindSetStatus: 'unavailable', blindSetAssets: 7}));
  assert.match(unavailable,
    /- 平均 S（盲测集未读到：这里的平均 S 包含保留样本，不可与前几轮对比）：42%/);
  // 整个文件里不许同时出现「已剔除」和「不计入平均」——
  // 导出件比屏幕更容易被当成存档证据引走。
  assert.doesNotMatch(unavailable, /已剔除/);
  assert.doesNotMatch(unavailable, /不计入平均/);
  // 计数：后端的 0（清单为空）与 7（假的折叠值）都不许上纸面，写「—」。
  assert.match(unavailable, /盲测集资产：—（未读到清单：不知道哪些设备是保留样本）/);
  assert.doesNotMatch(unavailable, /盲测集资产：0/);
  assert.doesNotMatch(unavailable, /盲测集资产：7/);

  const legacy = markdown(legacyFleet());
  assert.match(legacy, /- 平均 S（已剔除盲测集）：42%/, '旧后端：保持原来那句');
  assert.doesNotMatch(legacy, /不可与前几轮对比/);

  const withUnreadable = markdown(fleetFixture({unreadableReports: 5}));
  assert.match(withUnreadable, /- 另有 5 份读不懂——不是没采集，是我们没读懂/);
  assert.doesNotMatch(markdown(fleetFixture({unreadableReports: 0})), /读不懂/);
});

// ---------------------------------------------------------------- 页头

test('页头那句纪律与指标卡同一份状态，不许各说一套', async () => {
  const mod = await panel();
  if (!mod) {
    assert.match(source, /description=\{adversaryPageDescription\(fleet\)\}/, '渲染不可用时退回源码断言');
    return;
  }
  const description = (fleet) => mod.adversaryPageDescription(fleet);

  assert.match(description(fleetFixture({blindSetStatus: 'excluded'})), /计入行数但不计入平均/);
  assert.match(description(legacyFleet()), /计入行数但不计入平均/, '字段缺失：保持原来那句');
  // 还没有数据（首屏）：不许崩，也不许换成警告口径。
  assert.match(description(null), /计入行数但不计入平均/);

  const broken = description(fleetFixture({blindSetStatus: 'unavailable'}));
  // 这一条就是「同一屏两句话互相打脸」：页头说「计入行数但不计入平均」，
  // 而卡片已经改口说「包含保留样本」。
  assert.doesNotMatch(broken, /不计入平均/, '读失败时页头不许再说「不计入平均」');
  assert.doesNotMatch(broken, /已剔除/);
  assert.match(broken, /把保留样本也算了进去/);
  assert.match(broken, /不能与前几轮对比/);
});

// ---------------------------------------------------------------- 源码守卫

// 渲染测试能证明「现在没写死」，但读不住「以后又写回去」——先把原来那几行的形状钉死。
//
// 页头那一条只能落在源码上：AdversaryPage 自己用 useApi 取数，渲染不出「带着一份 fleet」
// 的形态，而静态字面量在无数据首屏上与 legacy 口径**逐字相同**，渲染断言分不出真假。
// 所以这里用两条一起钉：静态字面量不许回来 + 必须出现 description={adversaryPageDescription(fleet)}。
test('adversary.tsx 里不许再出现原来那两处硬编码', () => {
  assert.doesNotMatch(source, /hint:'已剔除盲测集'/, '指标卡的 hint 又变回硬编码了');
  assert.doesNotMatch(source, /- 平均 S（已剔除盲测集）/, 'Markdown 那一行又变回硬编码了');
  assert.doesNotMatch(source, /hint:'只打分，不调参'/, '盲测集计数卡的注解又变回硬编码了');
  assert.doesNotMatch(source, /盲测集只打分，不计入平均/, '导出口径行又变回硬编码了');
  assert.doesNotMatch(source, /description="S = 一致通道/, '页头 description 又变回静态字符串了');
  // 正方向：文案必须来自那三个函数，否则上面几条「不出现」可以靠删掉整行蒙过去。
  assert.match(source, /blindSetClaim\(/);
  assert.match(source, /blindSetScopeRule\(/);
  assert.match(source, /blindSetCountHint\(/);
  assert.match(source, /description=\{adversaryPageDescription\(fleet\)\}/);
});