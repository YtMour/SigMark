// adversary-blind-set.mjs 的类型声明。
//
// status 一律允许 undefined / null：旧后端没有盲测集状态字段，那一条路径必须能编译、
// 并且退回「已剔除盲测集」的原话（见 .mjs 里第 2 条纪律）。
export const BLIND_SET_EXCLUDED: 'excluded';
export const BLIND_SET_UNAVAILABLE: 'unavailable';
export function blindSetClaim(status?: string | null): string;
export function blindSetWarning(status?: string | null): boolean;
export function blindSetCountHint(status?: string | null): string;
export function blindSetScopeRule(status?: string | null): string;
export function unreadableSentence(count?: number | string | null): string;