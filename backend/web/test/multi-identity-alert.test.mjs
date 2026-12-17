import assert from 'node:assert/strict';
import {test} from 'node:test';
import {readdirSync, readFileSync} from 'node:fs';
import {multiIdentityAlert,noCoreEvidenceNote} from '../src/multi-identity-alert.mjs';

// G10 · 同资产身份分裂告警：判据两条轴（身份数 > 1 且核集数 === 1），
// 判词一份，表 / 一页纸 / markdown 导出三处共用。
//
// ## 钉的是什么
//
// S 板资产行以前只印「身份 41」这个数字：41 个身份 / 1 套核集本身就是结论
// （一块主板在演多个角色），但读表的人得自己算出来。这一组测试钉两件事：
//  1. 判据的两条轴各自都不能单独成立出告警——身份多而核集也多，是换机器或
//     核集截断，不是多身份同器件；核集唯一而身份唯一，是干干净净一台机器。
//  2. 渲染层三处都真的在问这个函数（读 tsx 源码数引用），不是只测了函数本身。

const asset=(identities,coreSets)=>({identities,coreSets});

test('two identities on one core set alert',()=>{
  const alert=multiIdentityAlert(asset(['NE2213','oriole',' Pixel 6'],['coreset-a']));
  assert.ok(alert,'两身份一核集必须出告警');
  assert.ok(alert.includes('3')||alert.includes('两')||alert.includes('3'),'判词带身份数');
  assert.ok(alert.includes('R-001'),'判词链接台账形状');
});

test('single identity never alerts',()=>{
  assert.equal(multiIdentityAlert(asset(['NE2213'],['coreset-a'])),null);
});

test('identities with multiple core sets are a different story',()=>{
  // 核集多于一条：换机器、截断或读错——印告警会把两种故事混成一种。
  assert.equal(multiIdentityAlert(asset(['NE2213','oriole'],['coreset-a','coreset-b'])),null);
});

test('degenerate shapes stay silent',()=>{
  assert.equal(multiIdentityAlert(asset([],[])),null);
  assert.equal(multiIdentityAlert(asset(['NE2213'],[])),null);
  assert.equal(multiIdentityAlert({}),null);
});

test('the render layer asks the same predicate in all three places',()=>{
  // 枚举一类文件而不是写死文件名：source_scan_guard 的同一条纪律跨语言——
  // 下一次 adversary 页拆文件时，这条测试跟着枚举走，而不是读死一个名字。
  const dir=new URL('../src/',import.meta.url);
  const candidates=readdirSync(dir).filter(name=>name.startsWith('adversary')&&name.endsWith('.tsx'));
  assert.equal(candidates.length,1,`adversary*.tsx 应恰有一份：${candidates.join(',')}`);
  const src=readFileSync(new URL(candidates[0],dir),'utf8');
  const uses=src.split('multiIdentityAlert').length-1;
  // import 1 + 一页纸 1 + markdown 表 1 + 屏幕表 2（徽章与 title）= 5 处引用。
  assert.ok(uses>=5,`adversary.tsx 引用 multiIdentityAlert 应至少 5 处，实际 ${uses}`);
  assert.ok(src.includes('multi-identity-alert.mjs'),'引用走模块而不是抄判词');
});
// 波3：G10 的告警盲区——多身份但核集全空。主告警沉默不等于没嫌疑。
test('no core evidence is named instead of silently passing',()=>{
  const blind={identities:['a','b'],coreSets:[]};
  assert.match(noCoreEvidenceNote(blind),/无核集证据/);
  assert.match(noCoreEvidenceNote(blind),/2 个声明身份/);
  assert.equal(noCoreEvidenceNote({identities:['a'],coreSets:[]}),null);
  assert.equal(noCoreEvidenceNote({identities:['a','b'],coreSets:['x']}),null);
  assert.equal(noCoreEvidenceNote(undefined),null);
});
