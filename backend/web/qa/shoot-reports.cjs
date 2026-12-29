// 报告动线截图：列表行快捷入口 / 阅读页吸顶页头+分类导航条 / 安全页深链。
// 用法：SIGMARK_QA_URL=http://127.0.0.1:48272 SIGMARK_QA_TOKEN=<token> node qa/shoot-reports.cjs [输出目录]
const {chromium}=require('playwright');
const fs=require('node:fs');
const path=require('node:path');
const origin=new URL(process.env.SIGMARK_QA_URL||'http://127.0.0.1:48272').origin;
const token=process.env.SIGMARK_QA_TOKEN||'';
const outDir=path.resolve(process.argv[2]||'output/ux-audit/reports-flow');

async function launch(){
  for(const channel of ['chrome','msedge',undefined]){
    try{return await chromium.launch(channel?{channel}:{});}catch{}
  }
  throw new Error('no browser');
}

(async()=>{
  fs.mkdirSync(outDir,{recursive:true});
  const browser=await launch();
  const ctx=await browser.newContext({viewport:{width:1440,height:900},colorScheme:'dark'});
  const page=await ctx.newPage();
  await page.goto(origin+'/');
  // 会话检查先行：密码框要等 /api/admin/session 判完才渲染，直接 count 会抢跑。
  const pw=page.locator('input[type=password]');
  await pw.waitFor({state:'attached',timeout:8000}).catch(()=>{});
  if(await pw.count()){
    await pw.fill(token);
    await page.locator('button',{hasText:'登录'}).click();
    await page.waitForTimeout(1200);
  }
  // 第一份报告的 id：安全页深链与阅读页都要用。
  const list=await (await ctx.request.get(origin+'/api/admin/reports?limit=1')).json();
  const rid=list.items?.[0]?.id;
  if(!rid)throw new Error('no report id');
  console.log('report',rid);

  await page.goto(origin+'/#reports');
  await page.waitForSelector('.report-row',{timeout:15000});
  await page.waitForTimeout(600);
  await page.screenshot({path:path.join(outDir,'reports-list.png'),fullPage:true});

  // 行内快捷入口存在性
  const quick=await page.locator('.report-row-item .row-action').count();
  console.log('row actions:',quick);

  // 阅读页：点第一行
  await page.locator('.report-row').first().click();
  await page.waitForSelector('.report-flow',{timeout:15000});
  await page.waitForSelector('.reader-catbar .cat-chip',{timeout:15000});
  await page.waitForTimeout(800);
  await page.screenshot({path:path.join(outDir,'reader-top.png')});

  // 滚下去：吸顶页头 + 吸顶导航条都应在场
  await page.mouse.wheel(0,1600);
  await page.waitForTimeout(700);
  await page.screenshot({path:path.join(outDir,'reader-scrolled.png')});

  // 点最后一个分类 chip：展开并滚到该组
  const chips=page.locator('.reader-catbar .cat-chip');
  const n=await chips.count();
  if(n){
    await chips.nth(n-1).click();
    await page.waitForTimeout(900);
    await page.screenshot({path:path.join(outDir,'reader-catbar-jump.png')});
  }

  // 安全页深链：从列表不点行直接到指纹安全
  await page.goto(origin+'/#security?report='+rid);
  await page.waitForSelector('.report-flow',{timeout:15000});
  await page.waitForTimeout(1500);
  await page.screenshot({path:path.join(outDir,'security-deeplink.png')});

  // 窄屏：快捷入口换行到行下方（复用同一 context，省一次登录）
  await page.setViewportSize({width:390,height:844});
  await page.goto(origin+'/#reports');
  await page.waitForSelector('.report-row',{timeout:15000});
  await page.waitForTimeout(600);
  await page.screenshot({path:path.join(outDir,'reports-narrow.png')});

  await browser.close();
  console.log('done ->',outDir);
})().catch(err=>{console.error(err);process.exit(1);});