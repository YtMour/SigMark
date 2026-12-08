package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// challengeBinding 的存储形态与写入顺序守卫。
//
// 报告的正文整份存进 `reports.body jsonb`，所以这个字段能不能被读到，
// 完全取决于它的 json tag 有没有写对。写错了不会报错——只会让
// 「这条 ATTESTED 是服务端下发还是客户端自编」这个信息在库里静默消失，
// 而那正是这个字段唯一存在的理由。
func TestChallengeBindingSurvivesStorageShape(t *testing.T) {
	report := Report{RequestID: "r-1", ChallengeBinding: challengeServerIssued}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	if !strings.Contains(string(encoded), `"challengeBinding":"server-issued"`) {
		t.Fatalf("json tag 不对，库里会丢这个字段：%s", encoded)
	}

	// 读回来：报告详情接口就是把 body 原样回吐，所以反序列化能拿到就说明接口能拿到。
	var decoded Report
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("反序列化失败：%v", err)
	}
	if decoded.ChallengeBinding != challengeServerIssued {
		t.Fatalf("读回 = %q，期望 %q", decoded.ChallengeBinding, challengeServerIssued)
	}
}

func TestChallengeBindingOmittedWhenAbsent(t *testing.T) {
	// 字段集 31 之前的报告没有这一项。omitempty 必须生效，
	// 否则旧报告重新入库时会凭空多出一个空字符串字段，
	// 让「没这个信息」看起来像「有这个信息但值是空」。
	encoded, err := json.Marshal(Report{RequestID: "r-2"})
	if err != nil {
		t.Fatalf("序列化失败：%v", err)
	}
	if strings.Contains(string(encoded), "challengeBinding") {
		t.Fatalf("空值不该出现：%s", encoded)
	}
}

// 客户端无权声明绑定强度。
//
// 这里是这个字段最容易破的地方：`DisallowUnknownFields` 拦不住客户端传
// `"challengeBinding":"server-issued"`——它是结构体里的**已知**字段，解码会照收。
// 于是防线只能落在 submit 里那句无条件重置上，而它的**位置**和它的存在同样重要：
//
//	重置在 classify 之前 → 客户端声明被清掉，只认服务端判定（正确）
//	重置在 classify 之后 → 把服务端刚判出来的结果也一起清掉（等于字段失效）
//
// 两个顺序错误都不会编译失败、不会让任何功能测试变红，所以只能靠源码守卫钉住。
func TestSubmitWipesClientClaimBeforeClassifying(t *testing.T) {
	// **整个包的源码，不只 main.go。**
	// 这条守卫钉的是「submit 里重置客户端声明 与 判定的先后顺序」。
	// 它们现在都在 main.go，但 main.go 是下一个最可能被拆的文件（路由 + 处理函数 +
	// 启动逻辑挤在一起）。写死文件名的守卫会在拆完那天静默变窄或直接变红——
	// 2026-12-09 同一形状已经出现过五次，元守卫 TestNoTestPinsASingleSourceFile 正在盯它。
	paths, globErr := filepath.Glob("*.go")
	if globErr != nil {
		t.Fatalf("枚举包内源文件失败：%v", globErr)
	}
	// 顺序比较**必须在同一个文件内**：三处代码的相对位置是这条守卫的全部内容，
	// 把多个文件拼起来比字节偏移量毫无意义（拼接顺序会决定结论）。
	scanned := 0
	text := ""
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("读 %s 失败：%v", path, err)
		}
		scanned++
		if strings.Contains(string(data), "classifyAttestationChallenge(ctx") {
			text = string(data)
		}
	}
	if scanned == 0 {
		t.Fatal("一个源文件都没扫到——守卫失去保护面")
	}
	if text == "" {
		t.Fatal("包内没有任何文件包含 classifyAttestationChallenge(ctx —— 守卫失去锚点")
	}

	reset := strings.Index(text, `report.ChallengeBinding = ""`)
	if reset < 0 {
		t.Fatal(`main.go 里没有 report.ChallengeBinding = ""：客户端可以自己声明绑定强度，` +
			"只要不发 attestationChallenge 就能把自生成链标成 server-issued")
	}
	classify := strings.Index(text, "classifyAttestationChallenge(ctx")
	if classify < 0 {
		t.Fatal("main.go 里找不到 classifyAttestationChallenge 调用，守卫失效")
	}
	assign := strings.Index(text, "report.ChallengeBinding = source")
	if assign < 0 {
		t.Fatal("服务端判定的绑定强度没有写回报告，这个字段永远是空的")
	}
	if !(reset < classify && classify < assign) {
		t.Fatalf("顺序不对：reset=%d classify=%d assign=%d。"+
			"要求 reset < classify < assign——reset 在后面会把服务端的判定也清掉，"+
			"assign 在 classify 前面则拿不到结果", reset, classify, assign)
	}
}
