import { useEffect, useState } from 'react';
import { refreshSeconds, saveRefreshSeconds } from './live';
import { EmptyState, Icon, PageHead } from './workspace-ui';
import { RequestError, errorMessage, request } from './console-api';

// 下载页与设置页从 console.tsx 搬到这里，是为了让三个页面的改动互不牵连：
// 调下载页的图标尺寸、改设置页的校验规则，都不必再滚过构建中心那 131 行。
// 两页与构建中心没有共享状态（各自 useState + 一次 GET），所以拆开不会生出新耦合；
// 也没有共享的纯函数，因此这个文件不 import 任何 console-* 模块——依赖是单向的。
// 名字仍然从 console.tsx 再导出，main.tsx 的三条 lazy 导入路径不动，分包边界就不动。

type Artifact = { version: string; versionCode: number; origin: string; sha256: string; size: number; signerSha256?: string };
export function Downloads() {
  const [value, setValue] = useState<Artifact>();
  const [state, setState] = useState('正在查询已发布版本…');
  useEffect(() => {
    const controller = new AbortController();
    request<Artifact>('/api/downloads/current', {signal: controller.signal}).then(setValue).catch(error => {
      if (!controller.signal.aborted) setState(error instanceof RequestError && error.status === 404 ?
        '暂无发布包。' : errorMessage(error));
    });
    return () => controller.abort();
  }, []);
  return <main className="workspace">
    <PageHead section="downloads" description="在连接同一局域网的 Android 手机上打开本页。"/>
    <section className="panel release-panel">
      {value ? <>
        <div className="release-front"><img src="/sigmark-icon.png" alt="" width="64" height="64"/>
          <div><span className="workspace-badge">当前内网测试版</span><h2>SigMark 印迹 {value.version}</h2>
            <p className="muted">Android 8.0 及以上 · {(value.size / 1048576).toFixed(1)} MiB</p></div>
          <a className="button-link primary" href="/downloads/sigmark.apk" download><Icon name="download"/>下载 APK</a>
        </div>
        <details className="release-verify"><summary>查看版本与签名校验</summary>
        <dl className="release-data"><dt>报告接收地址</dt><dd><code>{value.origin}</code></dd>
          <dt>内部版本号</dt><dd>{value.versionCode??'—'}</dd>
          <dt>APK 校验值</dt><dd><code>{value.sha256}</code></dd>
          {value.signerSha256&&<><dt>签名证书 SHA-256</dt><dd><code>{value.signerSha256}</code></dd></>}</dl>
        </details>
      </> : <EmptyState title={state} loading={state.startsWith('正在')}/>}
    </section>
    <section className="panel console-panel install-guide"><h2>安装后如何提交报告</h2>
      <ol><li><strong>打开印迹</strong><small>检查手机显示的设备和网络信息。</small></li>
        <li><strong>预览报告</strong><small>点「上传报告」，可核对将发送的内容。</small></li>
        <li><strong>确认上传</strong><small>看到回执后，可在后台报告档案中查看。</small></li></ol>
    </section>
  </main>;
}

type Settings = { batch: string; uploadsEnabled: boolean };
export function SettingsPage() {
  const [value, setValue] = useState<Settings>();
  const [saved, setSaved] = useState<Settings>();
  const [saving, setSaving] = useState(false);
  const [notice, setNotice] = useState('');
  const [interval,setIntervalChoice]=useState(refreshSeconds);
  const [prefNotice,setPrefNotice]=useState('');
  useEffect(() => {
    const controller = new AbortController();
    request<Settings>('/api/admin/settings', {signal: controller.signal}).then(response => {
      setValue(response); setSaved(response);
    }).catch(error => { if (!controller.signal.aborted) setNotice(errorMessage(error)); });
    return () => controller.abort();
  }, []);
  const dirty = value && (value.batch !== saved?.batch || value.uploadsEnabled !== saved?.uploadsEnabled);
  return <main className="workspace">
    <PageHead section="settings" description="服务器的接收规则和当前浏览器的显示偏好分开保存。"/>
    <div className="console-grid settings-grid">
    <section className="panel console-panel">
      <h2>报告接收 <span className="tag">服务器设置</span></h2>
      <p className="muted">新报告会自动打上标签，方便在档案中按测试阶段筛选。修改只影响之后上传的报告。</p>
      {!value&&!notice&&<p role="status">正在读取服务器设置…</p>}
      {value && <form className="console-form" onSubmit={async event => {
        event.preventDefault();
        setSaving(true); setNotice('');
        try {
          const result = await request<Settings>('/api/admin/settings', {method:'PUT',body:JSON.stringify(value)});
          setValue(result); setSaved(result); setNotice('设置已保存。');
        } catch (error) { setNotice(errorMessage(error)); }
        finally { setSaving(false); }
      }}>
        <label>新报告标签（批次）<input required disabled={saving} maxLength={32} pattern={String.raw`[a-z0-9][a-z0-9\x2d]{0,31}`} value={value.batch}
          onChange={event => setValue({...value, batch:event.target.value})}/></label>
        <label className="inline-check"><input type="checkbox" disabled={saving} checked={value.uploadsEnabled}
          onChange={event => setValue({...value, uploadsEnabled:event.target.checked})}/> 接收手机报告</label>
        <div className="actions form-action-row">
          <button disabled={!dirty || saving}>{saving ? '正在保存…' : '保存接收设置'}</button>
          {dirty&&<button type="button" className="secondary" disabled={saving} onClick={()=>{setValue(saved);setNotice('已放弃未保存的修改。');}}>放弃修改</button>}
        </div>
      </form>}
      <details className="setting-help"><summary>什么时候需要修改报告标签？</summary>
        <p>日常可保留 <code>lan-direct</code>。刷机前后可分别用 <code>mi8-before</code> 和 <code>mi8-after</code>，再按标签筛选样本。</p>
      </details>
      {notice && <p role="status">{notice}</p>}
    </section>
    <section className="panel console-panel"><h2>浏览与刷新 <span className="tag">本浏览器</span></h2>
      <label>自动刷新频率<select value={interval} onChange={event=>{
        const choice=Number(event.target.value);
        try{saveRefreshSeconds(choice);setIntervalChoice(choice);setPrefNotice('已保存到当前浏览器。');}
        catch{setPrefNotice('浏览器存储不可用，请检查隐私设置。');}
      }}><option value={0}>关闭</option><option value={5}>每 5 秒</option><option value={10}>每 10 秒</option><option value={30}>每 30 秒</option></select></label>
      <p className="muted">仅在页面可见时同步列表首页。查看历史页或勾选资产时暂停，保留操作位置。</p>
      {prefNotice&&<p role="status">{prefNotice}</p>}
    </section>
    </div>
    <section className="panel console-panel"><h2>服务信息</h2><dl className="release-data">
      <dt>当前服务</dt><dd><code>{location.origin}</code></dd>
      <dt>报告保存</dt><dd>PostgreSQL 长期归档</dd>
      <dt>登录会话</dt><dd>有效期 7 天，可从导航栏锁定</dd>
    </dl></section>
  </main>;
}
