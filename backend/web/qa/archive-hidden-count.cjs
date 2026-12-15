// 报告列表的「被隐藏份数」提示：空数组不再等于「库空了」。
//
// 前提：归档里至少有 1 份在回收站（用一个合成报告造，见 backend/scripts/qa-report-ledger.ps1），
// 环境变量：SIGMARK_QA_URL、SIGMARK_QA_TOKEN、SIGMARK_QA_TRASHED（期望的 trashed 数）。
//
// 只做 GET：页面里任何非 GET 请求都会被中止并记为失败，所以这个脚本不会改归档。
const {chromium}=require('playwright');
const assert=require('node:assert/strict');
const base=new URL(process.env.SIGMARK_QA_URL).origin;
const token=process.env.SIGMARK_QA_TOKEN;
const trashed=Number(process.env.SIGMARK_QA_TRASHED||'0');

async function run(){
  assert(token,'需要 SIGMARK_QA_TOKEN');
  assert(trashed>0,'需要 SIGMARK_QA_TRASHED>0：没被隐藏的报告就没有提示可验');
  const browser=await chromium.launch({headless:true,...(process.env.SIGMARK_QA_BROWSER?{channel:process.env.SIGMARK_QA_BROWSER}:{})});
  try{
    const page=await browser.newPage({viewport:{width:390,height:820},serviceWorkers:'block'});
    page.setDefaultTimeout(10000);
    const violations=[];
    page.on('pageerror',error=>{if(!/Transition was skipped/.test(error.message))violations.push(error.message);});
    await page.route('**/*',async route=>{
      const req=route.request(),url=new URL(req.url());
      if(req.method()!=='GET'){violations.push(req.method()+' '+url.pathname);return route.abort();}
      if(url.origin!==base)return route.abort();
      if(!url.pathname.startsWith('/api/admin/'))return route.continue();
      const response=await route.fetch({headers:{...req.headers(),authorization:'Bearer '+token},maxRedirects:0});
      return route.fulfill({response});
    });
    await page.goto(base+'/#reports');
    const notice=page.getByRole('status').filter({hasText:/回收站/});
    await notice.first().waitFor();
    const text=await notice.first().innerText();
    // 提示必须带出确切份数，否则读者无法判断「隐藏了多少」和「是不是全被删了」。
    assert.match(text,new RegExp('另有 '+trashed+' 份报告在回收站'));
    // 同一页上报告行照常渲染：提示是补充，不是替代。
    assert(await page.locator('.report-list li').count()>0,'提示出现了却没有报告行');
    // 「没有匹配报告」这条空态此时不该出现——那正是事故里被读错的那句话。
    assert.equal(await page.getByText('没有匹配报告').count(),0);
    assert.deepEqual(violations,[]);
    console.log(`PASS archive hidden count: ${trashed} 份在回收站被明写，报告行照常渲染，纯 GET。`);
  }finally{await browser.close();}
}
run().catch(error=>{console.error(error);process.exit(1);});