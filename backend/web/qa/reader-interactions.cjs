// 阅读页折叠交互的浏览器走查：W1 修完后「跳至分类先展开再滚入」与
// 「筛选自动展开」只有代码走查，没有一条命令真点过。这个脚本把四条路径点一遍：
//   ① 缺省态：只开第一组；② 全部展开 / 全部折叠；③ 跳至分类：目标组展开且滚入视口；
//   ④ 状态筛选与搜索：有匹配行的组自动展开，清空后回到缺省。
// 只读不写库：不点保存、不点上传。用法：
//   SIGMARK_QA_URL=… SIGMARK_QA_TOKEN=… node qa/reader-interactions.cjs [报告UUID]
const {chromium} = require('playwright');
const fs = require('fs');
const BASE = process.env.SIGMARK_QA_URL || 'http://127.0.0.1:48272';
const TOKEN = process.env.SIGMARK_QA_TOKEN || fs.readFileSync('D:/SigMark/output/admin_token.txt', 'utf8').trim();
const REPORT = process.argv[2] || '48af4cca-c1e7-479e-85ca-36ac7531cbcb';

let failures = 0;
function check(name, ok, detail) {
  console.log((ok ? 'PASS ' : 'FAIL ') + name + (detail ? '  · ' + detail : ''));
  if (!ok) failures++;
}

async function openGroups(page) {
  return page.evaluate(() => [...document.querySelectorAll('.parameter-group')]
    .filter(group => group.querySelector('ul')).length);
}
function totalGroups(page) {
  return page.evaluate(() => document.querySelectorAll('.parameter-group').length);
}

(async () => {
  const browser = await chromium.launch({channel: 'chrome'});
  const context = await browser.newContext({viewport: {width: 1440, height: 900}});
  const login = await context.request.post(BASE + '/api/admin/login', {
    data: {token: TOKEN}, headers: {'X-SigMark-Admin': '1', Origin: BASE},
  });
  check('登录 200', login.status() === 200, 'HTTP ' + login.status());
  const page = await context.newPage();
  await page.goto(BASE + '/#reports?report=' + REPORT);
  await page.waitForSelector('.parameter-group', {timeout: 30000});
  await page.waitForTimeout(800);

  // ① 缺省：只开第一组。
  const total = await totalGroups(page);
  const initial = await openGroups(page);
  check('缺省只开第一组', initial === 1, total + ' 组中开了 ' + initial);

  // ② 全部展开 / 全部折叠。
  await page.click('.reader-states button:has-text("全部展开")');
  check('全部展开', (await openGroups(page)) === total);
  await page.click('.reader-states button:has-text("全部折叠")');
  check('全部折叠', (await openGroups(page)) === 0);

  // ③ 跳至分类：选第三组，断言它展开且标题滚进视口。
  const labels = await page.$$eval('.reader-controls label:has(select) select option',
    options => options.map(option => option.value).filter(Boolean));
  const target = labels[2];
  await page.selectOption('.reader-controls label:has(select) select', target);
  await page.waitForTimeout(600);
  const targetOpen = await page.evaluate(key => {
    const group = document.getElementById('react-:r0:-' + key) ||
      [...document.querySelectorAll('.parameter-group')].find(g => g.querySelector('h2')?.id.endsWith('-' + key));
    if (!group) return {open: false, inView: false};
    const rect = group.querySelector('h2').getBoundingClientRect();
    return {open: !!group.querySelector('ul'), inView: rect.top >= 0 && rect.top < innerHeight};
  }, target);
  check('跳至分类展开目标组', targetOpen.open, '目标 ' + target);
  check('目标组标题滚入视口', targetOpen.inView);

  // ④ 状态筛选：点「受限」，有匹配行的组应全部展开；清空后回缺省。
  await page.click('.reader-states button:has-text("受限")');
  await page.waitForTimeout(600);
  const filtered = await openGroups(page);
  const filteredTotal = await totalGroups(page);
  check('筛选态自动展开有匹配的组', filtered > 1, filteredTotal + ' 组中开了 ' + filtered);
  await page.click('.reader-states button:has-text("受限")');
  await page.waitForTimeout(400);
  check('清空筛选回到缺省', (await openGroups(page)) === 1);

  await browser.close();
  console.log(failures ? 'FAILURES ' + failures : 'ALL PASS');
  process.exitCode = failures ? 1 : 0;
})().catch(error => {console.error(error); process.exit(1);});