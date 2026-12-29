// 构建中心改版目检：登录一次，截 #builds 的三种形态——整页、展开工单、发布对话框。
// 只开表单和对话框，不提交任何东西。用法：
//   SIGMARK_QA_URL=http://127.0.0.1:48272 SIGMARK_QA_TOKEN=<token> node qa/shoot-builds.cjs [输出目录]
const {chromium}=require('playwright');
const {mkdirSync}=require('node:fs');
const {join}=require('node:path');

const origin=new URL(process.env.SIGMARK_QA_URL||'http://127.0.0.1:48272').origin;
const token=process.env.SIGMARK_QA_TOKEN;
const out=process.argv[2]||'../../output/ux-audit/builds-redesign';

async function channel(){
  for(const c of ['chrome','msedge','']){try{const b=await chromium.launch({headless:true,...(c?{channel:c}:{})});await b.close();return c||undefined;}catch{}}
  return undefined;
}
async function main(){
  mkdirSync(out,{recursive:true});
  const ch=await channel();
  const browser=await chromium.launch({headless:true,...(ch?{channel:ch}:{})});
  const context=await browser.newContext({viewport:{width:1440,height:900},colorScheme:'dark'});
  const login=await context.request.post(origin+'/api/admin/login',{
    data:{token},headers:{'X-SigMark-Admin':'1',Origin:origin},
  });
  console.log('登录 HTTP',login.status());
  const page=await context.newPage();
  await page.goto(origin+'/#builds',{waitUntil:'load'});
  await page.waitForTimeout(2600);
  await page.screenshot({path:join(out,'builds-wide.png'),fullPage:true});
  console.log('整页 →',join(out,'builds-wide.png'));

  // 展开工单
  const toggle=page.getByRole('button',{name:'新建构建'});
  if(await toggle.count()){
    await toggle.first().click({timeout:8000}).catch(err=>console.log('展开失败',err.message));
    await page.waitForTimeout(600);
    await page.screenshot({path:join(out,'builds-form.png'),fullPage:true});
    console.log('工单展开 →',join(out,'builds-form.png'));
    await page.getByRole('button',{name:'收起构建表单'}).first().click({timeout:8000}).catch(()=>{});
    await page.waitForTimeout(400);
  }
  // 对话框不截了：第一页所有行的 versionCode 都 ≤ 当前发布 109，「准备发布」全禁用，
  // 点它只会等到超时。有比 109 新的构建时这页才会开对话框。

  // 窄屏
  const cookies=await context.cookies();
  const narrow=await browser.newContext({viewport:{width:390,height:844},colorScheme:'dark'});
  await narrow.addCookies(cookies);
  const npage=await narrow.newPage();
  await npage.goto(origin+'/#builds',{waitUntil:'load'});
  await npage.waitForTimeout(2600);
  await npage.screenshot({path:join(out,'builds-narrow.png'),fullPage:true});
  console.log('窄屏 →',join(out,'builds-narrow.png'));

  await browser.close();
}
main().catch(err=>{console.error(err);process.exitCode=1;});