// 趋势区块拍屏：盲测集清单没读到的窗口里，把「清单没读到」徽标与
// 「不可比」文案一起截下来（§1738 的真机现场证据）。
//
// 用法：SIGMARK_QA_URL=http://<bind>:<port> SIGMARK_QA_TOKEN=<token> node adversary-trend.cjs [out.png]
// 令牌走 route 拦截注入 Bearer 头——控制台页面本身不存令牌，与其他 qa 脚本同一套。
const {chromium} = require('playwright');

const origin = process.env.SIGMARK_QA_URL;
const token = process.env.SIGMARK_QA_TOKEN;
const out = process.argv[2] || 'output/adversary-trend.png';
if(!origin || !token) throw Error('SIGMARK_QA_URL + SIGMARK_QA_TOKEN required');

(async () => {
  const browser = await chromium.launch();
  const page = await browser.newPage({viewport: {width: 1680, height: 1400}});
  await page.route(origin + '/**', route => {
    const request = route.request();
    if(request.url().includes('/api/')){
      return route.continue({headers: {...request.headers(), authorization: 'Bearer ' + token}});
    }
    return route.continue();
  });
  await page.goto(origin + '/#adversary');
  await page.waitForSelector('#survive-trend', {timeout: 30000});
  await page.waitForTimeout(3000);
  const panel = page.locator('section:has(> .pane-title > h2#survive-trend)').first();
  const text = await panel.innerText();
  const badge = text.includes('清单没读到');
  const sentence = text.includes('盲测集清单没读到');
  await panel.screenshot({path: out});
  console.log('badge:', badge, 'sentence:', sentence, 'saved:', out);
  if(!badge) throw Error('趋势区块里没有「清单没读到」徽标——拍到的不是 unavailable 窗口');
  await browser.close();
})().catch(error => {console.error(error); process.exit(1);});