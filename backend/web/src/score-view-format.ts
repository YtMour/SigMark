// 数值与形态的**格式化小工具**：把 JSON 里什么形状都可能出现的字段收窄成渲染能用的值。
//
// 为什么单独一层：这些小函数被轴、cap、缺口、真伪轴四处共用。留在主入口里它们会变成
// 「谁都能顺手再加一个」的公共池，主入口也就再也压不到 120 行；放到具体分区里又会出现
// 三份各自实现的 finite()，三份就会各自漂移。
//
// 这一层只做「收窄 + 排版」，不做判断：判断（计不计入总分、下面这几条谁能压档）在
// score-view-sections.ts，结论文案在 score-view-labels.ts。

import {bandOrder} from './score-view-labels.ts';
import type {Band} from './score-view-types';

// NaN / Infinity / 字符串数字都不是「读数」：只认有限数。
export const finite = (value: unknown): number | null =>
  typeof value === 'number' && Number.isFinite(value) ? value : null;
// 比例 → 百分数。null 必须原样返回 null：调用方用 `?? '未记录'` 区分「0%」与「未记录」，
// 这里若顺手写成 '0%'，就等于替一份没记录覆盖率的报告补了一个读数。
export const percent = (value: number | null): string | null => value === null ? null : Math.round(value * 100) + '%';
export const strings = (value: unknown): string[] =>
  Array.isArray(value) ? value.filter((item): item is string => typeof item === 'string') : [];
export const list = <T,>(value: unknown): T[] => Array.isArray(value) ? value as T[] : [];

// 五档映射的逆运算：不认识的 band（新版本后端可能加档）一律落到 '?'，不上色、不猜档。
// 它和 bandOrder 必须同源，否则「顺序」和「合法性」会各说一套。
export function bandOf(raw: unknown): Band {
  const text = typeof raw === 'string' ? raw.trim() : '';
  return bandOrder.includes(text as Band) ? text as Band : '?';
}
