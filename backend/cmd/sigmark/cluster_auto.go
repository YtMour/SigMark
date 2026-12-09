package main

import (
	"context"
	"log"
	"sync"
	"time"
)

// 簇表是派生数据，重算以前只有两个入口：后台点按钮、调用 rebuild 接口。
// 2026-11-28 实测暴露了后果：一份 19:40 到的报告，簇表还是 19:34 算的，
// 于是「簇内报告数之和」比「活跃报告数」少一份。读者的第一反应会是「有一台设备没归属」，
// 而真相是「表旧了六分钟」。派生数据陈旧必须自己被修掉，或者至少被标出来，
// 不能指望有人记得点重算——那种依赖第一次忘掉就变成了错误结论。

// clusterGuard 保证同一时刻只有一个重算在跑。重算是全量扫描，两个人同时点会互相等锁，
// 而 N 份报告连着上传会排成 N 次全量扫描；TryLock 让后到的请求直接跳过——
// 前一次重算扫描的是同一份库，它算完之后本来就包含后到的那份。
var clusterGuard sync.Mutex

// staleClusterReports 数出「晚于最近一次重算入库」的活跃报告。
//
// 判据用 received_at 而不是 captured_at：簇表是「按库里有什么算的」，
// 采样时间早于上报时间是常态（采集完隔几天才上传），拿采样时间比会把刚上传的旧报告
// 当成「早就该算进去」而永远判陈旧。
func (s server) staleClusterReports(ctx context.Context) (int, error) {
	var stale int
	err := s.db.QueryRow(ctx, `SELECT count(*) FROM reports r
	  WHERE r.trashed_at IS NULL
	    AND r.received_at > coalesce((SELECT max(c.rebuilt_at) FROM device_clusters c), '-infinity'::timestamptz)`).
		Scan(&stale)
	return stale, err
}

// nudgeClusters 在写入路径之后被调用：有新报告进库就让簇表跟上。
//
// 它不阻塞上报响应（采集端不该为了一次后台派生计算多等一秒），失败也只写日志——
// 重算失败的后果是「簇表旧了」，不是「报告丢了」，把上报改成 503 是本末倒置。
func (s server) nudgeClusters(reason string) {
	if !clusterGuard.TryLock() {
		// 已经有一次重算在跑，它算的库比这次请求更新，没有理由排队。
		return
	}
	go func() {
		defer clusterGuard.Unlock()
		// 请求的 context 在响应写完后就取消了；派生计算要活到它自己结束。
		ctx, cancel := context.WithTimeout(context.WithoutCancel(context.Background()), 120*time.Second)
		defer cancel()
		stale, err := s.staleClusterReports(ctx)
		if err != nil {
			log.Printf("cluster staleness check failed (%s): %v", reason, err)
			return
		}
		if stale == 0 {
			return
		}
		result, err := s.rebuildClusters(ctx)
		if err != nil {
			log.Printf("cluster rebuild failed (%s, %d stale reports): %v", reason, stale, err)
			return
		}
		log.Printf("cluster rebuild after %s: %d stale reports, clusters=%v expectations=%v",
			reason, stale, result["clusters"], result["expectations"])
	}()
}

// startClusterGuard 是兜底：上传之外的路径也会让簇表变旧——恢复回收站、
// 撤销合并、改归属。这些入口不值得各埋一次钩子，两分钟扫一次「有没有比簇表新的活跃报告」
// 比在每个写入点复制粘贴一段重算逻辑更难写错。
func (s server) startClusterGuard() {
	go func() {
		ticker := time.NewTicker(clusterGuardInterval)
		defer ticker.Stop()
		for range ticker.C {
			s.nudgeClusters("guard")
		}
	}()
}

const clusterGuardInterval = 2 * time.Minute

// clusterStalenessSentence 一句话说清「这张表能不能用」，供接口和界面共用。
// 返回空字符串表示不陈旧，调用方就不该往响应里塞一个「一切正常」的字段——
// 恒存在的好消息会被读成装饰。
func clusterStalenessSentence(stale int) string {
	if stale <= 0 {
		return ""
	}
	return "簇表比库里的报告旧：有报告是在上次重算之后入库的，下面这些计数暂不包含它们。"
}

// clusterStalenessUnknownHint 是「这次没查成」时的那句话。
//
// 它必须与 clusterStalenessSentence(0) 的空串**不同**：旧代码在查询失败时留下
// stale=0 + hint=""，于是「检查失败」与「真的不旧」在响应里逐字节相同。
// 这两件事对运维的指令相反——一个该去修库，一个可以放心用这张表。
const clusterStalenessUnknownHint = "陈旧检查失败：这张簇表比库里的报告旧了多少是**未知**，不是「不旧」。" +
	"下面这些计数能不能用，这一屏答不了——先查库连接再重算一次。"

// clusterStaleness 是 listDeviceClusters 里「陈旧检查」这一段对外的全部内容。
//
// 三态必须分开，Check 就是那个「到底查成没查成」：
//
//	· 查到且 stale==0 → Checked=true, Reports=0, Hint=""（不陈旧，不多话）
//	· 查到且 stale>0  → Checked=true, Reports=N, Hint=那句陈旧提示
//	· 没查成          → Checked=false, Reports=nil（JSON null）, Hint=「未知」
//
// Reports 用指针：读失败时必须是 null。0 会被读成「一份都不旧」，而那正是这次要消灭的断言。
type clusterStaleness struct {
	Checked bool
	Reports *int
	Hint    string
}

// clusterStalenessOf 是纯函数：把 (数字, err) 翻译成上面那个三态。
func clusterStalenessOf(stale int, err error) clusterStaleness {
	if err != nil {
		return clusterStaleness{Hint: clusterStalenessUnknownHint}
	}
	value := stale
	return clusterStaleness{Checked: true, Reports: &value, Hint: clusterStalenessSentence(stale)}
}
