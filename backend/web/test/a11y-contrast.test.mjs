// 无障碍与对比度回归：把「看起来还行」变成可测量的断言。
//
// 为什么要写成测试：配色是 CSS 里的几个十六进制值，改一个人肉看不出问题，
// 而在深色界面上「muted 文字变淡」是最常见的退化——它不会报错，只会让人眯眼。
// 这里直接从 console-design.css 里读 token 算 WCAG 对比度，改坏了就红。
//
// 阈值取 WCAG 2.1 AA：
//   - 正文/小字 4.5:1
//   - 大字号与图标/边框类 3:1
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const css = readFileSync(fileURLToPath(new URL('../src/console-design.css', import.meta.url)), 'utf8');

/** 取第一个同名自定义属性的值。后出现的同名 :root 块是覆盖，所以取最后一次出现。 */
function token(name) {
  const pattern = new RegExp('--' + name + ':\\s*([^;]+);', 'g');
  let value = null;
  for (const match of css.matchAll(pattern)) value = match[1].trim();
  return value;
}

function hex(value) {
  const match = /^#([0-9a-f]{6})$/i.exec(value || '');
  assert.ok(match, '期望 6 位十六进制颜色，实际是 ' + value);
  const n = parseInt(match[1], 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

/** WCAG 相对亮度。 */
function luminance([r, g, b]) {
  const channel = (v) => {
    const s = v / 255;
    return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
  };
  return 0.2126 * channel(r) + 0.7152 * channel(g) + 0.0722 * channel(b);
}

function contrast(foreground, background) {
  const a = luminance(hex(token(foreground)));
  const b = luminance(hex(token(background)));
  const [light, dark] = a > b ? [a, b] : [b, a];
  return (light + 0.05) / (dark + 0.05);
}

const cases = [
  // [前景, 背景, 最低比值, 为什么]
  ['muted', 'panel', 4.5, '次要说明文字（大量出现在每页描述里）'],
  ['muted', 'canvas', 4.5, '画布上的说明文字'],
  ['mint', 'panel', 4.5, '强调文字与链接'],
  ['tone-ok-fg', 'tone-ok-bg', 4.5, '成功标签'],
  ['tone-warn-fg', 'tone-warn-bg', 4.5, '警告标签（对抗页的缺口列表就用它）'],
  ['tone-error-fg', 'tone-error-bg', 4.5, '错误标签（冲突通道）'],
  ['tone-muted-fg', 'tone-muted-bg', 4.5, '中性标签'],
  ['border', 'panel', 1.3, '面板描边只需可见，不必达到文字对比'],
];

for (const [foreground, background, minimum, why] of cases) {
  test(`${foreground} / ${background} 对比度 ≥ ${minimum}（${why}）`, () => {
    const ratio = contrast(foreground, background);
    assert.ok(
      ratio >= minimum,
      `${foreground}=${token(foreground)} 对 ${background}=${token(background)} 只有 ${ratio.toFixed(2)}:1，低于 ${minimum}:1`,
    );
  });
}

// 键盘可达性：焦点环必须在两组 token 上都可辨（深色画布 + 面板上都要看得见）。
test('焦点环颜色在画布与面板上都有足够对比', () => {
  for (const background of ['canvas', 'panel']) {
    const ratio = contrast('mint', background);
    assert.ok(ratio >= 3, `焦点环在 ${background} 上只有 ${ratio.toFixed(2)}:1`);
  }
});

// 现代 Web 基线里最容易漏的两条：原生控件跟随深色、跳转链接有样式。
test('设置了 color-scheme: dark（原生滚动条与表单控件跟随深色）', () => {
  assert.match(css, /color-scheme:\s*dark/);
});

test('跳到内容链接有样式，且不是在页面顶部常驻可见', () => {
  assert.match(css, /\.skip-workspace/, '跳转链接缺少样式，会以普通链接形式常驻页面顶部');
  assert.match(css, /\.skip-workspace:focus/, '跳转链接缺少聚焦样式，键盘用户看不到它');
});

// 布局回归：这三个页面曾经紧贴视口边缘、宽表把整页顶出横向滚动条。
// 根因是页面根元素没带 .workspace（padding + grid 间隙都由它提供），
// 以及 .table-wrap 没有 overflow 容器。两条一起坏，观感就是「卡片被切掉一截」。
test('宽表有横向滚动容器，不会把整页顶宽', () => {
  const block = /\.console-shell \.table-wrap \{[^}]*\}/.exec(css);
  assert.ok(block, '.table-wrap 规则丢失');
  assert.match(block[0], /overflow-x:\s*auto/, '.table-wrap 缺少 overflow-x: auto，宽表会把整页顶出视口');
});

for (const page of ['consistency.tsx', 'adversary.tsx', 'report-compare.tsx']) {
  test(`${page} 的根元素带上 workspace（否则页面内容会紧贴边缘）`, () => {
    const source = readFileSync(fileURLToPath(new URL('../src/' + page, import.meta.url)), 'utf8');
    assert.match(
      source,
      /className="workspace[ "]/,
      page + ' 的根元素没有 workspace 类：内边距会丢，页面内容紧贴视口边缘',
    );
  });
}
