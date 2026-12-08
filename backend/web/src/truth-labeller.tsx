import {useEffect,useState} from 'react';
import {errorMessage,request} from './console-api';

// 真值标注：把「这份报告是真机还是伪装」记下来，供准确率与逐条判据的误报账使用。
//
// ## 为什么放在报告详情页
//
// 标注只能在**看过报告之后**做：看到硬件读数、看到缺口、看到扣分，才谈得上判断。
// 放到独立页面意味着要来回跳两次，实际结果是没人标——上一轮 `byCode` 表里
// 只有 4 份标注就是这个原因。
//
// ## 三条纪律
//
// 1. **备注必填**。半年后没人知道当初凭什么这么判，而标注是会改的（先判伪装、复核后改诚实）。
// 2. **不显示「准确率」**。这块只记事实，不解释；解释放在判准程度那一页。
// 3. **判定链不读它**。这里写的是 `report_truth`，判定只读 `reports`，两边没有共享代码
//    （`TestJudgmentPathNeverReadsGroundTruth` 扫源码守着）。

type TruthState = {
  reportId:string;
  labelled:boolean;
  groundTruth?:string;
  note?:string;
  labelledAt?:string;
};

const labels:{value:'honest'|'disguised';title:string;hint:string}[] = [
  {value:'honest',title:'诚实设备',hint:'真机、未改机：它被扣分就是我们的误报'},
  {value:'disguised',title:'伪装/改机',hint:'改过属性、换过镜像或跑在虚拟化里'},
];

export function TruthLabeller({reportId}:{reportId:string}) {
  const [state,setState]=useState<TruthState|null>(null);
  const [picked,setPicked]=useState<'honest'|'disguised'|''>('');
  const [note,setNote]=useState('');
  const [busy,setBusy]=useState(false);
  const [feedback,setFeedback]=useState('');
  const [error,setError]=useState('');

  useEffect(()=>{
    let alive=true;
    setState(null);setFeedback('');setError('');setPicked('');setNote('');
    request<TruthState>('/api/admin/reports/'+reportId+'/truth').then(data=>{
      if(!alive)return;
      setState(data);
      if(data.labelled){
        setPicked((data.groundTruth==='honest'||data.groundTruth==='disguised')?data.groundTruth:'');
        setNote(data.note??'');
      }
    }).catch(err=>{if(alive)setError(errorMessage(err));});
    return()=>{alive=false;};
  },[reportId]);

  const save=async()=>{
    if(!picked){setError('先选一项：诚实设备 / 伪装改机。');return;}
    if(!note.trim()){setError('备注必填：写清凭什么这么判（例如「自购原版机，未刷机」）。');return;}
    setBusy(true);setError('');setFeedback('');
    try{
      const saved=await request<TruthState>('/api/admin/reports/'+reportId+'/truth',{
        method:'POST',
        body:JSON.stringify({groundTruth:picked,note:note.trim()}),
      });
      setState({...saved,labelled:true});
      setFeedback('已记录。准确率与逐条判据的误报账会把它算进去。');
    }catch(err){setError(errorMessage(err));}
    finally{setBusy(false);}
  };

  return <section className="panel truth-labeller" aria-label="真值标注">
    <div className="pane-title">
      <div>
        <h3>真值标注</h3>
        <p className="muted">人工判断，不是判定结果。判定链不读这张表。</p>
      </div>
      <span className={'tag '+(state?.labelled?'security-review':'security-context')}>
        {state?.labelled?('已标注 · '+(state.groundTruth==='honest'?'诚实':'伪装')):'未标注'}
      </span>
    </div>

    {error&&<p role="alert" className="error">{error}</p>}
    {feedback&&<p role="status" className="muted">{feedback}</p>}
    {state?.labelled&&<p className="muted">上次标注：{state.labelledAt}。改判会覆盖，但备注必须重写。</p>}

    <div className="truth-choices" role="radiogroup" aria-label="这份报告的真值">
      {labels.map(option=>
        <button key={option.value} type="button" role="radio" aria-checked={picked===option.value}
          className={'chip'+(picked===option.value?' is-active':'')}
          onClick={()=>setPicked(option.value)} title={option.hint}>
          {option.title}
        </button>)}
    </div>

    <label className="truth-note">
      <span>备注（必填）</span>
      <textarea rows={2} value={note} maxLength={500}
        placeholder="例如：自购原版 Pixel 6，原厂签名，未刷机"
        onChange={event=>setNote(event.target.value)}/>
    </label>

    <div className="truth-actions">
      <button type="button" className="primary" disabled={busy} onClick={()=>void save()}>
        {busy?'正在记录…':(state?.labelled?'更新标注':'记录标注')}
      </button>
      {state?.labelled&&<span className="muted">改判只需重选并重写备注。</span>}
    </div>
  </section>;
}
