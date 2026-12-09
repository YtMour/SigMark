package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// 簇表的陈旧检查：**查失败 ≠ 不陈旧**。
//
// ## 旧形状
//
// `listDeviceClusters` 在 `staleClusterReports` 失败时留下 stale=0、hint=""，
// 而 `clusterStalenessSentence(0)` 正好返回空串——于是响应里「检查失败」与
// 「真的不旧」逐字节相同：`staleReports: 0`，没有 staleHint。
//
// ## 为什么这很贵
//
// 这个端点是「簇表能不能用」的唯一出口。查失败时它回一句沉默的「不旧」，运维就会拿着
// 一张可能缺了最新报告的表去做机型对照，而那种错**事后没有任何痕迹**——表格本身是自洽的。
//
// 修法不是 panic、也不是 503（陈旧提示是附加信息，为它让整个接口失败是本末倒置）：
// 补一个「未知」状态（stalenessChecked=false + staleReports=null + 一句明说「未知」的 hint）。

func TestClusterStalenessFailureIsUnknownNotZero(t *testing.T) {
	failed := clusterStalenessOf(0, errors.New("connection refused"))
	if failed.Checked {
		t.Fatal("查询失败却标成 checked：读者没有任何办法知道这个 0 是查出来的还是默认值")
	}
	if failed.Reports != nil {
		t.Fatalf("查询失败却给了一个数字 %d：那会被读成「一份都不旧」", *failed.Reports)
	}
	if failed.Hint == "" {
		t.Fatal("查询失败却没有 hint：沉默就是「一切正常」的同义词")
	}
	if !strings.Contains(failed.Hint, "未知") {
		t.Fatalf("hint 没有说「未知」：%q", failed.Hint)
	}
	// 反向：这句话不能与「真的不旧」的空串、也不能与「确实陈旧」那句话混同。
	if failed.Hint == clusterStalenessSentence(0) || failed.Hint == clusterStalenessSentence(5) {
		t.Fatalf("read-failure 与正常路径共用了同一句话：%q", failed.Hint)
	}

	// wire 上必须是 null，而不是 0。
	raw, err := json.Marshal(map[string]any{
		"staleReports":     failed.Reports,
		"staleHint":        failed.Hint,
		"stalenessChecked": failed.Checked,
	})
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	for _, want := range []string{`"staleReports":null`, `"stalenessChecked":false`, `"staleHint":"`} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("响应缺少 %s：%s", want, raw)
		}
	}
	if strings.Contains(string(raw), `"staleReports":0`) {
		t.Fatalf("读失败时仍然发了 0：%s", raw)
	}
}

// 响应体（handler 真正发出去的那张 map）必须带上这三个字段。
// 只测纯函数的话，handler 忘了把 staleness 写进响应，守卫照样绿。
func TestClusterListResponseCarriesStalenessState(t *testing.T) {
	failed := clusterStalenessOf(0, errors.New("boom"))
	raw, err := json.Marshal(clusterListBody(json.RawMessage(`[]`), nil, failed))
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	for _, want := range []string{`"staleReports":null`, `"stalenessChecked":false`, `"staleHint":"`} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("响应缺少 %s：%s", want, raw)
		}
	}
	// 正常路径：数字在，checked=true。
	ok, err := json.Marshal(clusterListBody(json.RawMessage(`[]`), nil, clusterStalenessOf(2, nil)))
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	if !strings.Contains(string(ok), `"staleReports":2`) || !strings.Contains(string(ok), `"stalenessChecked":true`) {
		t.Fatalf("正常路径响应形状不对：%s", ok)
	}
}

// 正常路径不许被这次改动带偏：数字照旧，hint 只在真陈旧时出现。
func TestClusterStalenessNormalPathStaysQuiet(t *testing.T) {
	fresh := clusterStalenessOf(0, nil)
	if !fresh.Checked || fresh.Reports == nil || *fresh.Reports != 0 {
		t.Fatalf("不陈旧时 = %+v，想要 checked + 0", fresh)
	}
	if fresh.Hint != "" {
		t.Fatalf("不陈旧却附了一句话：%q（恒存在的好消息会被读成装饰）", fresh.Hint)
	}

	stale := clusterStalenessOf(3, nil)
	if !stale.Checked || stale.Reports == nil || *stale.Reports != 3 {
		t.Fatalf("陈旧时 = %+v，想要 checked + 3", stale)
	}
	if stale.Hint != clusterStalenessSentence(3) {
		t.Fatalf("陈旧提示改了口：%q vs %q", stale.Hint, clusterStalenessSentence(3))
	}
	// 三态必须两两可区分，否则「修好了」只发生在注释里。
	if fresh.Hint == stale.Hint {
		t.Fatal("不陈旧与陈旧用了同一句 hint")
	}
}
