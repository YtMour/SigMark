// unknown-states.mjs 的类型声明。
//
// 所有入参都允许 null / undefined：两种「不知道」的成因正是靠 null 与缺失分开的
// （explicit / absent），类型上必须都能传进来，否则调用方会为了通过 tsc 先编一个默认值——
// 那恰好是这次要修掉的错。

export const UNKNOWN: string;
export const UNKNOWN_EXPLICIT: 'explicit';
export const UNKNOWN_ABSENT: 'absent';

export type CoverageBlockedState = 'blocked' | 'none' | 'explicit' | 'absent';
export type RateState = 'known' | 'explicit' | 'absent';
export type TotalsState = 'known' | 'explicit' | 'absent';
export type DriftVerdictState = 'known' | 'unknown' | 'unrecognized' | 'absent';
export type TrendState = 'none' | 'compared' | 'unknown';

export interface TrendPointLike {
  direction?: string | null;
  delta?: number | null;
  /** §1738：这一刻盲测集清单读没读到（excluded / unavailable）。 */
  blindSetStatus?: string | null;
}

export interface TrendComparison {
  state: TrendState;
  arrow: string;
  reason: string;
  text: string;
}

export function coverageBlockedState(value?: readonly unknown[] | null): CoverageBlockedState;
export function coverageBlockedSummary(
  payload?: {blockedButScored?: string[] | null} | null,
): string;

export function coverageRateState(value?: number | null): RateState;
export function coverageRate(key?: {availabilityRate?: number | null} | null): string;

export function coverageSampleState(
  sampled?: {reports?: number; models?: number; fieldSets?: number[] | null} | null,
): 'known' | 'explicit' | 'absent';
export function coverageSampleText(
  payload?: {sampled?: {reports?: number; models?: number; fieldSets?: number[] | null} | null} | null,
): string;

export function compareTotalsState(
  totals?: {same?: number; changed?: number; onlyA?: number; onlyB?: number; statusChanged?: number; total?: number} | null,
): TotalsState;
export function compareTotalsText(document?: {totals?: unknown} | null): string;

export function compareRelevantText(document?: {scoringRelevant?: string[] | null} | null): string;

export const DRIFT_VERDICTS: string[];
export function driftVerdictState(verdict?: string | null): DriftVerdictState;
export function driftUnknownHeadline(withFingerprint: number): string;
export function driftUnrecognizedHeadline(verdict: string): string;
export function driftMissingVerdictHeadline(): string;

export const TREND_NO_PREVIOUS: string;
export function trendComparison(point?: TrendPointLike | null, previous?: TrendPointLike | null): TrendComparison;
export function trendDeltaText(delta?: number | null): string;
export function trendUnknownText(comparison?: TrendComparison | null): string;

export function disguisedReportsText(value?: number | null): string;
export function disguisedReportsCaveat(assets?: readonly {disguisedReports?: number | null}[] | null): string;

export function compareDiffState(groups?: readonly unknown[] | null): 'known' | 'explicit' | 'absent';
export function compareDiffUnknownText(state: 'known' | 'explicit' | 'absent'): string;
export function coverageGroupsState(groups?: readonly unknown[] | null): 'known' | 'explicit' | 'absent';
export function coverageGroupsUnknownText(state: 'known' | 'explicit' | 'absent'): string;
