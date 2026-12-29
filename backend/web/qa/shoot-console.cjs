// 观感审计用的截图器：登录一次，把 12 个工作区 + 报告阅读页逐页全幅截图。
// 只读：不点按钮、不改数据。用法：
//   SIGMARK_QA_URL=http://127.0.0.1:48272 SIGMARK_QA_TOKEN=<token> \
//   node qa/shoot-console.cjs [输出目录] [报告UUID]
// 通道选择沿用 run-browser-qa.cjs 的规矩：系统 chrome/msedge 优先。
const {chromium}=require('playwright');
const {mkdirSync}=require('node:fs');
const {join}=require('node:path');

const origin=new URL(process.env.SIGMARK_QA_URL||'http://127.0.0.1:48272').origin;
const token=process.env.SIGMARK_QA_TOKEN;
const out=process.argv[2]||'../../output/ux-audit/web';
const reportId=process.argv[3]||'';
if(!token){console.error('需要 SIGMARK_QA_TOKEN');process.exitCode=1;process.exit(1);}

const routes=[
  ['reports','报告档案'],['assets','资产管理'],['clusters','硬件簇'],['consistency','硬件一致性'],
  ['security','指纹安全'],['adversary','对抗攻防'],['compare','报告对比'],['lab','验收工作台'],
  ['builds','构建中心'],['downloads','应用下载'],['settings','设置'],
];
if(reportId)routes.splice(1,0,['reports?report='+reportId,'报告阅读']);

async function channel(){
  for(const c of ['chrome','msedge']){try{const b=await chromium.launch({headless:true,channel:c});await b.close();return c;}catch{}}
  return undefined;
}
async function main(){
  mkdirSync(out,{recursive:true});
  const ch=await channel();
  const browser=await chromium.launch({headless:true,...(ch?{channel:ch}:{})});
  const context=await browser.newContext({colorScheme:'dark',viewport:{width:1440,height:900}});
  // X-SigMark-Admin 与 Origin 都带上：admin.go 的同源闸对 POST 两个都要（缺一个 403）。
  const login=await context.request.post(origin+'/api/admin/login',{
    data:{token},headers:{'X-SigMark-Admin':'1',Origin:origin},
  });
  console.log('登录 HTTP',login.status());
  const page=await context.newPage();
  for(const [route,name] of routes){
    await page.goto(origin+'/#'+route,{waitUntil:'load'});
    await page.waitForTimeout(2600);
    const file=join(out,route.split('?')[0]+(route.includes('?')?'-reader':'')+'.png');
    await page.screenshot({path:file,fullPage:true});
    console.log(name,'→',file);
  }
  // 窄屏：导航与列表在 390 宽下的样子（只截三页代表）。
  // 会话 cookie 必须带过去：新 context 是干净罐子，不带cookie就截成访客页——
  // 第一轮窄屏截图全是空态就是这么来的。
  const cookies=await context.cookies();
  const narrow=await browser.newContext({colorScheme:'dark',viewport:{width:390,height:844}});
  await narrow.addCookies(cookies);
  const npage=await narrow.newPage();
  for(const route of ['reports','assets','security']){
    await npage.goto(origin+'/#'+route,{waitUntil:'load'});
    await npage.waitForTimeout(2600);
    const file=join(out,'narrow-'+route+'.png');
    await npage.screenshot({path:file,fullPage:true});
    console.log('窄屏',route,'→',file);
  }
  await browser.close();
}
main().catch(error=>{console.error(error);process.exitCode=1;});