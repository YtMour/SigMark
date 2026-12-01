import {useCallback,useEffect,useRef,useState} from 'react';
import {errorMessage,request} from './console';

// 共享数据层：一个 path 只有一套取数语义。
//
// 为什么要有这一层：
//   在此之前，每个页面都各自写一遍 useEffect + fetch + loading + error + 429 退避。
//   加一页就抄一遍，抄错了（漏 abort、漏 429 重试、把错误吞成空数组）不会报错，
//   只会让两个页面在同一个接口上静默地给出不同结论——这种不一致比崩溃难查得多。
//   收敛到一处之后，缓存、并发合并、轮询、卸载清理只有一份实现，改一次全站一起改。
//
// 四个刻意的取舍：
//   1. 缓存 15 秒：后台几乎所有的 GET 都是「同一个人反复切页签」。
//      退回来直接吃缓存，既省下 429 预算，也不会让刚看过的表格先闪成空白再长回来。
//   2. 同 path 并发合并：三个面板同时挂载会各拉一份存活率。
//      合并成一次之后，服务端承受的压力才反映「有几个人在看」，而不是「DOM 渲染了几次」。
//   3. refresh() 绕缓存：刚写完台账的人不该再看到 15 秒前的旧行。
//      失效与绕缓存是两件事：失效管别人的下一次挂载，绕缓存管自己这一次。
//   4. document.hidden 时跳过这一轮：藏起来的标签页没人看，
//      继续打服务端只会跟正在看的那个页面抢同一份限流预算。
//      例外是「还没有数据」的首次加载：它要是被吞掉，页面就永远停在空白。

const CACHE_TTL_MS=15000;

type Options={pollSeconds?:number;enabled?:boolean};
export type ApiState<T>={data:T|undefined;error:string;loading:boolean;refresh:()=>void};

const cache=new Map<string,{value:unknown;at:number}>();
const inFlight=new Map<string,Promise<unknown>>();

// 代次：invalidate 之后，早发起、晚返回的那条请求不能把刚被写脏的值又塞回缓存。
let generation=0;

function readCache<T>(path:string):T|undefined{
  const hit=cache.get(path);
  if(!hit||Date.now()-hit.at>=CACHE_TTL_MS)return undefined;
  return hit.value as T;
}

async function loadApi<T>(path:string,bypass:boolean):Promise<T>{
  if(!bypass){
    const cached=readCache<T>(path);
    if(cached!==undefined)return cached;
    // 同一个 path 已经有人在飞就别再发一份：搭车比并发更容易过限流。
    const pending=inFlight.get(path) as Promise<T>|undefined;
    if(pending)return pending;
  }
  const started=generation;
  const promise=request<T>(path).then(value=>{
    // 期间代次变了说明有人写过数据，这份回答已经是旧的，不配进缓存。
    if(started===generation)cache.set(path,{value,at:Date.now()});
    return value;
  });
  if(bypass)return promise;
  inFlight.set(path,promise);
  // 成功失败都要摘掉登记：一条失败记录留在表里，后续请求会一直挂在它上面。
  const settle=()=>{if(inFlight.get(path)===promise)inFlight.delete(path);};
  void promise.then(settle,settle);
  return promise;
}

// prefix 省略＝全清。写入类操作后按接口前缀清，别让一次写把全站缓存推倒重拉。
export function invalidateApi(prefix?:string){
  generation++;
  for(const key of [...cache.keys()])if(!prefix||key.startsWith(prefix))cache.delete(key);
}

export function useApi<T>(path:string,options:Options={}):ApiState<T>{
  const pollSeconds=options.pollSeconds??0;
  const enabled=options.enabled??true;
  const [data,setData]=useState<T|undefined>(()=>readCache<T>(path));
  const [error,setError]=useState('');
  const [loading,setLoading]=useState(enabled&&readCache<T>(path)===undefined);
  const [ticket,setTicket]=useState({n:0,force:false});
  const hasData=useRef(data!==undefined);
  const lastPath=useRef(path);

  useEffect(()=>{
    if(!enabled){
      // 关掉的探针不能继续挂着 loading，否则界面永远显示「读取中」。
      setLoading(false);
      return;
    }
    // 换 path 就是换了数据源：留着上一页的行，只会被读成新接口的答案。
    if(lastPath.current!==path){
      lastPath.current=path;
      const hit=readCache<T>(path);
      hasData.current=hit!==undefined;
      setData(hit);
      setError('');
    }
    let disposed=false;
    let timer:ReturnType<typeof setTimeout>|undefined;
    const schedule=()=>{
      if(pollSeconds>0&&!disposed)timer=setTimeout(()=>{void tick(false);},pollSeconds*1000);
    };
    async function tick(bypass:boolean){
      // 后台标签页跳过这一轮，但保留轮询：人切回来下一轮自己就接上了，不需要谁重新挂载。
      // 只有「已经有数据」的轮次才跳过：一次性的首次加载若在后台被吞掉，
      // 页面会永远停在空白（pollSeconds=0 时没有下一轮可以补救），那比多打一个请求糟得多。
      if(document.hidden&&hasData.current){
        schedule();
        return;
      }
      // 轮询不切 loading：每 N 秒把整块表格闪成一次「读取中」，比不显示更干扰读数。
      if(bypass||!hasData.current)setLoading(true);
      try{
        const value=await loadApi<T>(path,bypass);
        if(disposed)return;
        hasData.current=true;
        setData(value);
        setError('');
      }catch(cause){
        if(disposed)return;
        // 失败不清 data：缓存过期后断网，把算好的表格擦成空白，比留一份旧数据更糟。
        setError(errorMessage(cause));
      }finally{
        if(!disposed)setLoading(false);
        schedule();
      }
    }
    void tick(ticket.force);
    return ()=>{disposed=true;clearTimeout(timer);};
  },[path,enabled,pollSeconds,ticket]);

  const refresh=useCallback(()=>{
    // 换一个对象身份让 effect 重跑：force 让这一轮绕开缓存，n 保证身份一定变。
    setTicket(value=>({n:value.n+1,force:true}));
  },[]);

  return {data,error,loading,refresh};
}
