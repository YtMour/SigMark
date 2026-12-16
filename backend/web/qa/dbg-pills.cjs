// 一次性调试：对抗攻防「按机器看存活率」通道列的 .channel-pills 到底吃没吃到样式。
const {chromium} = require('playwright');
const fs = require('fs');
const BASE = process.env.SIGMARK_QA_URL || 'http://127.0.0.1:48272';
const TOKEN = process.env.SIGMARK_QA_TOKEN || fs.readFileSync('D:/SigMark/output/admin_token.txt', 'utf8').trim();
(async () => {
  const browser = await chromium.launch({channel: 'chrome'});
  const ctx = await browser.newContext({viewport: {width: 1440, height: 900}});
  const res = await ctx.request.post(BASE + '/api/admin/login', {
    data: {token: TOKEN},
    headers: {'X-SigMark-Admin': '1', Origin: BASE},
  });
  const page = await ctx.newPage();
  await page.goto(BASE + '/#adversary');
  await page.waitForSelector('.channel-pills', {timeout: 20000});
  const info = await page.evaluate(() => {
    const div = document.querySelector('.channel-pills');
    const td = div.closest('td');
    const table = div.closest('table');
    const cs = getComputedStyle(div);
    const tdcs = getComputedStyle(td);
    return {
      display: cs.display, minWidth: cs.minWidth, flexWrap: cs.flexWrap,
      divRect: div.getBoundingClientRect().width,
      tdRect: td.getBoundingClientRect().width,
      tableLayout: getComputedStyle(table).tableLayout,
      tableWidth: getComputedStyle(table).width,
      children: div.children.length,
      firstChildRect: div.children[0]?.getBoundingClientRect().width,
    };
  });
  console.log(JSON.stringify(info, null, 2));
  await browser.close();
})().catch(e => {console.error(e); process.exit(1);});