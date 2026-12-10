import {test} from 'node:test';
import assert from 'node:assert/strict';
import {modelCodenameConflictBesideGap, reasonLabelOf, scoreView} from '../src/score-view.ts';
import {render} from './render-panel.mjs';

// H7：MODEL_CODENAME_MISMATCH 的标签与后端实现相反。
//
// 后端事实（model_codenames.go）：对同一对键（system.model / system.device），
//   1. 缺口 MODEL_CODENAME_MISMATCH —— 回答「这条通道核过没有」；
//   2. 若代号属于另一台已登记机型，再发一条 10 分扣分 MODEL_CODENAME_CONFLICT。
// 两档都发：缺口 0 分，扣分 10 分。lemonadep 明确登记在 le2123（一加 9 Pro）名下，
// 所以「表未全覆盖」是错的；「不扣分」更是与同屏的 -10 直接矛盾。
//
// 反证：把标签改回「表未全覆盖 / 不扣分」，或用旧的 0 分断言，本文件第 1、2 条会红。

const report = (extra = {}) => ({
  version: 'sigmark-score/10', value: 78, band: 'B', bandLabel: '有疑点',
  coverage: 0.94, coverageLabel: '大部分可判', decisive: false,
  axes: [
    {code: 'declaration', label: '声明一致性', weight: 40, score: 70, coverage: 1, deductions: []},
    {code: 'behavior', label: '行为风险', weight: 35, score: 100, coverage: 1, deductions: []},
    {code: 'usage', label: '使用真实性', weight: 25, score: 100, coverage: 1, deductions: []},
  ],
  caps: [],
  undetermined: [{
    axis: 'declaration', keys: ['system.model', 'system.device'],
    reason: 'MODEL_CODENAME_MISMATCH',
  }],
  undecidedReasons: ['field_set_no_environment'],
  ...extra,
});

const conflictDeduction = {
  code: 'MODEL_CODENAME_CONFLICT', label: 'model_codename_conflict', points: 10,
  keys: ['system.model', 'system.device'],
  detail: '型号 NE2213 的代号应为 ne2213 / le2123，实测却报 lemonadep——那是另一台已登记型号的代号。',
};

test('MODEL_CODENAME_MISMATCH no longer claims 表未覆盖 or 不扣分', () => {
  const text = reasonLabelOf('MODEL_CODENAME_MISMATCH');
  // 旧文案写的是「表未全覆盖」，两种写法都必须挡住：它们都在说同一件错事。
  assert.equal(text.includes('表未覆盖'), false, '标签仍然说对照表没覆盖');
  assert.equal(text.includes('表未全覆盖'), false, '标签仍然说对照表没全覆盖');
  assert.equal(text.includes('不扣分'), false, '标签仍然说不会扣分');
  // 它必须说清这个缺口本身是什么：两个字段互相打架。
  assert.match(text, /型号/);
  assert.match(text, /代号/);
  assert.match(text, /互相打架/);
  // 也要说清扣分那一面：代号属于另一台已登记机型时会另记一条扣分。
  assert.match(text, /另一台已登记机型/);
  assert.match(text, /另记一条扣分/);
});

test('a report that carries both the gap and the 10-point deduction links them on screen', t => {
  const raw = report({
    axes: [
      {...report().axes[0], deductions: [conflictDeduction]},
      report().axes[1], report().axes[2],
    ],
  });
  const view = scoreView(raw);

  // 前置：同一份报告里两条都在，否则下面的联动断言在测空气。
  assert.equal(view.ledger.length, 1);
  assert.equal(view.ledger[0].code, 'MODEL_CODENAME_CONFLICT');
  assert.equal(view.ledger[0].pointsText, '-10');
  assert.equal(view.undetermined.length, 1);
  assert.equal(view.undetermined[0].reason, 'MODEL_CODENAME_MISMATCH');
  // 缺口那条必须补一句「同屏的扣分项可能已就此扣分」——两者是同一件事的两个面向。
  assert.ok(view.undetermined[0].reasonText.includes(modelCodenameConflictBesideGap.trim()));
  assert.match(view.undetermined[0].reasonText, /同屏的扣分项可能已就此扣分/);
  assert.equal(view.undetermined[0].reasonText.includes('不扣分'), false);
  assert.equal(view.undetermined[0].reasonText.includes('表未覆盖'), false);
  assert.equal(view.undetermined[0].reasonText.includes('表未全覆盖'), false);

  const html = render('ScorePanel', {score: raw});
  if (html === null) { t.skip('render harness unavailable'); return; }

  // 缺口行本身不显示原因码（只显示人话），所以断言人话里同时有「对不上」和联动句。
  assert.ok(html.includes('型号与设备代号对不上'), '缺口没有上屏');
  assert.ok(html.includes('同屏的扣分项可能已就此扣分'),
    '缺口没有说明同屏扣分项与它是同一件事');
  assert.ok(html.includes('data-deduction="MODEL_CODENAME_CONFLICT"'), '扣分项没有上屏');
  assert.ok(html.includes('-10'), '扣分点数没有上屏');
  assert.equal(html.includes('不扣分'), false, '界面仍然写着「不扣分」');
  assert.equal(html.includes('表未覆盖'), false, '界面仍然写着「表未覆盖」');
  assert.equal(html.includes('表未全覆盖'), false, '界面仍然写着「表未全覆盖」');
});

test('without the deduction the gap does not pretend a deduction is on screen', () => {
  // 数据驱动：只有缺口、没有扣分时，不能凭空说「同屏的扣分项」。
  const view = scoreView(report());
  assert.equal(view.ledger.length, 0);
  assert.equal(view.undetermined[0].reasonText.includes('同屏的扣分项'), false);
  // 但「若该代号属于另一台已登记机型，会另记一条扣分」是这条缺口的固有含义，仍然要说。
  assert.match(view.undetermined[0].reasonText, /另记一条扣分/);
});
