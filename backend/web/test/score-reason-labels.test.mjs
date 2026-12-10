import {test} from 'node:test';
import assert from 'node:assert/strict';
import {reasonLabelOf} from '../src/score-view.ts';

// 后端能发出的每一个缺口原因码，前端都必须有一句人话。
//
// ## 这条守卫补的是一个跨语言缺口
//
// 后端 `score.go` 的 `undeterminedBookkeepingReasons()` 已经有一条守卫：
// 每个码都必须定义一个常量、必须能被某个探针产出。前端也有一条：
// `undecidedReasonLabels` 与 `CODES` 逐一对应。
//
// **但两者之间没有守卫**。后端新加一个码，前端表里没有 → 界面原样端出
// `SOC_UNREGISTERED` 给运维看。这不会让任何测试变红：
//   - 后端那条守卫只看后端自己的表；
//   - 前端那条守卫只看前端自己的表。
//
// 这和长度上限是同一类问题（两端各有一份数字，没人检查它们相等）。
// 解法也一样：两侧各钉一份**相同清单**，改一侧不改另一侧就红。
//
// ## 清单来源
//
// 与 `backend/cmd/sigmark/score.go` 的 `undeterminedReasonVocabulary()` 一一对应。
// 改那边必须改这里。故意写成字面量：从后端读会退化成同义反复。
const BACKEND_REASON_CODES = [
  // 字段四态
  'UNAVAILABLE',
  'RESTRICTED',
  'NOT_ARCHIVED',
  'ERROR',
  // 记账码：读到了，问题在我们这边
  'PROFILE_UNSET',
  'SOC_FREQ_UNCOMPARABLE',
  'UNPARSEABLE_RAM',
  'QEMU_FLAG_ZERO',
  'UNRECOGNISED_BOOT_FLAG',
  'UNPARSEABLE_PARTITION_DATES',
  // 字段集 32–34
  'SOC_UNREGISTERED',
  'BELOW_ATTRIBUTION_FLOOR',
  'AMBIGUOUS_POLICY_TOKENS',
  // 一直存在但从未有过中文文案的两条（2026-12-04 加这条守卫时才发现）。
  // UNPARSEABLE_PARTITION_DATES 已在上面「记账码」一组里，这里只补漏掉的那条。
  'UNMAPPED_SDK_LEVEL',
  // 白名单配套：判定依据里有未归类的名字（不扣分，只现形）
  'UNCLASSIFIED_BASIS',
  'PROBE_FAILED',
  // 型号 ↔ 代号对不上。它是**缺口**，同屏可能另有一条 10 分扣分；
  // 标签不能说「不扣分」或「表未覆盖」（见 score-h7-codename-label.test.mjs）。
  'MODEL_CODENAME_MISMATCH',
];

test('every backend reason code becomes a Chinese sentence', () => {
  for (const code of BACKEND_REASON_CODES) {
    const text = reasonLabelOf(code);
    assert.ok(
      text && text.length >= 4,
      `${code} 没有中文说明：运维会看到原始码`,
    );
    // 人话里不能再出现代码本身——那说明这张表只是把码抄了一遍。
    assert.equal(
      text.includes(code),
      false,
      `${code} 的文案里还带着代码：${text}`,
    );
  }
});

test('the labels are distinct enough to act on', () => {
  // 两个码如果文案一样，运维就没法按它决定下一步做什么。
  const seen = new Map();
  for (const code of BACKEND_REASON_CODES) {
    const text = reasonLabelOf(code);
    if (seen.has(text)) {
      assert.fail(
        `${code} 与 ${seen.get(text)} 的文案相同（${text}）：` +
          `两个码给同一条建议，等于只分了一个码`,
      );
    }
    seen.set(text, code);
  }
});

test('an unknown code still passes through rather than being guessed', () => {
  // 与后端更旧的版本沟通时，猜含义比留白更危险。
  assert.equal(reasonLabelOf('SOMETHING_FROM_THE_FUTURE'), 'SOMETHING_FROM_THE_FUTURE');
});
