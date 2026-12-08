import { useEffect, useRef, useState } from 'react';
import { request, errorMessage } from './console-api';
import type { Row } from './reports';
import type { Action } from './assets-parts';

// 为什么对话框单独一片文件：它是这一页唯一「有自己生命周期」的东西——
// 挂载时 showModal、卸载时 close、保存中锁住取消。它跟列表的 props 只有三个洞
// （action+rows 进来，close/done 出去），跟页头、表格没有一处共享，合在一起只会让
// 两者互相牵连：改确认框的按钮文案要去翻资产表的结构。
const actionNames = {trash:'移入回收站',restore:'恢复报告',purge:'永久删除'};

// 危险操作的确认：勾中的行在这里重新列一遍，因为它们此刻不在阅读焦点上。
// 永久删除还要手打 DELETE——下拉菜单点两下就删库是最容易误触的形态，
// 而这个对话框存在的全部意义就是拦那一下误触。
export function Confirm({action,rows,close,done}:{action:Action;rows:Row[];close:()=>void;done:()=>void}){
  const dialog=useRef<HTMLDialogElement>(null);
  const [confirmation,setConfirmation]=useState('');
  const [saving,setSaving]=useState(false);
  const [error,setError]=useState('');
  useEffect(()=>{const node=dialog.current;node?.showModal();return ()=>node?.close();},[]);
  return <dialog ref={dialog} aria-labelledby="asset-confirm-title" className="manage-dialog" onCancel={e=>{e.preventDefault();if(!saving)close();}}>
    <form onSubmit={async event=>{
      event.preventDefault();
      if(saving)return;
      setSaving(true);setError('');
      try{
        await request('/api/admin/reports/manage',{method:'POST',body:JSON.stringify({action,ids:rows.map(r=>r.id),confirmation})});
        done();
      }catch(err){setError(errorMessage(err));setSaving(false);}
    }}>
      <h2 id="asset-confirm-title">{actionNames[action]} · {rows.length} 份</h2>
      <p className="muted">{action==='purge'?'报告将从数据库永久移除。':action==='trash'?'报告将从档案隐藏，可在回收站恢复。':'报告将重新出现在档案库。'}</p>
      <ul>{rows.map(row=><li key={row.id}>{row.report.model} · {row.batch} · <code>{row.id.slice(0,8)}</code></li>)}</ul>
      {action==='purge'&&<label>输入 DELETE 确认<input autoComplete="off" value={confirmation} onChange={e=>setConfirmation(e.target.value)}/></label>}
      {error&&<p className="error" role="alert">{error}</p>}
      <div className="actions"><button type="button" className="secondary" disabled={saving} onClick={close}>取消</button>
      <button disabled={saving||(action==='purge'&&confirmation!=='DELETE')} className={action==='purge'?'danger':undefined}>{saving?'处理中…':actionNames[action]}</button></div>
    </form>
  </dialog>;
}
