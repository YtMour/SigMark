package main

// CPU_CORE_COUNT_MISMATCH 的**文案方向**守卫。
//
// ## 为什么这条文案值得一条测试
//
// 这句文案是运维在面板上读到的唯一解释，也是跨语言对账的基准：后端注释、前端标签
// （score-view-labels.ts 的 CPU_CORE_COUNT_MISMATCH）与判据本体必须说同一件事。
// 2026-12-10 之前它说的恰好是**反的**：注释写「coresConfigured 大于 cores
// （已配置核数不可能超过总数）」，而 cpu_core_count.go 里报的是 `cores > configured`
// （`if cores <= configured { return nil }`）。方向写反没人发现，因为：
//
//   - 判据方向本身**已经**被 TestCoresCannotExceedConfigured /
//     TestCoresSilentOnRealValues 钉住了（12 > 8 报、6/8 沉默）——所以代码是对的；
//   - 而**文案**没有任何东西检查。读注释的人会以为「配置 > 可用」才是缺陷，
//     于是拿这句话去对账的人得到的是反的结论。
//
// 同一条注释里还有第二个坑：旧文案写「cpuParts 的核数之和与 cpu.cores 不符」——
// 那条判据 BL16 已否掉、代码已删（理由见 cpu_core_count.go 头部：sum < cores 无法区分
// 「某一核读失败」与「声明了不存在的核」）。文案留着它，等于让人以为那条检查还在跑。
// 所以这里同时断言「核集 / cpuParts」**不出现**：文案里提到一个不存在的判据，
// 比没有文案更糟——它会让人去查一条永远不会报的缺口。
//
// ## 为什么读源文件
//
// 与 reason_labels_crosslang_test.go 同一个理由：这里要证的是「那句话说的是什么」，
// 不是「它渲染成什么样」。读源文件是纯文本匹配，零依赖，不要求先构建前端。

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// scoreReasonSource 读**整个 score_reason*.go 家族**，而不是点名一个文件。
//
// 元守卫 TestNoTestPinsASingleSourceFile 存在的理由就是这个：2026-12-09 那一轮拆分里，
// 五条守卫因为写死单个源文件名而**静默变窄**或直接变红。原因码常量将来若再拆成
// score_reasons_*.go，这条文案守卫必须跟着一起看到；写死 `score_reasons.go` 会让它
// 在某次纯搬家之后仍然「绿着」，而保护面已经少了一半。
func scoreReasonSource(t *testing.T) string {
	t.Helper()
	matches, err := filepath.Glob("score_reason*.go")
	if err != nil {
		t.Fatalf("枚举 score_reason*.go：%v", err)
	}
	var builder strings.Builder
	read := 0
	sort.Strings(matches)
	for _, path := range matches {
		// 测试文件本身不算「文案所在处」：它里面引用常量名是为了定位，不是为了说明语法。
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("读 %s：%v（读不到等于没检查，那正是本次缺陷的形状）", path, err)
		}
		read++
		builder.Write(data)
		builder.WriteString("\n")
	}
	if read == 0 {
		t.Fatalf("score_reason*.go 一个都没读到：这条守卫不许在读不到源文件时静默通过")
	}
	return builder.String()
}

// TestCoreCountReasonWordingMatchesTheCodeDirection 钉住这两处文案的方向与范围。
func TestCoreCountReasonWordingMatchesTheCodeDirection(t *testing.T) {
	// 后端：常量上方那段注释（整族文件，理由见 scoreReasonSource）。
	backend := scoreReasonSource(t)
	// 前端：用现有的跨语言读取器，它枚举整个 score-view* 家族，
	// 这样以后再次拆分文件时守卫不会**静默变窄**（见那个函数的注释）。
	frontend := frontendScoreViewSource(t)

	cases := []struct {
		name string
		// marker 定位这条原因码的那一行；文案取它**上方紧邻的注释块**加上它本身。
		marker string
		source string
		// mustHave 是方向的锚：「可用核数」说清比较的左项，「配置」说清右项。
		mustHave []string
		// mustNotHave 是已删除的判据与相反的措辞：出现即说明文案又漂回旧说法。
		mustNotHave []string
	}{
		{
			name:        "后端注释",
			marker:      "const scoreReasonCoreCountMismatch",
			source:      backend,
			mustHave:    []string{"可用核数", "配置"},
			mustNotHave: []string{"核集", "cpuParts"},
		},
		{
			name:        "前端标签",
			marker:      "CPU_CORE_COUNT_MISMATCH:",
			source:      frontend,
			mustHave:    []string{"可用核数", "配置"},
			mustNotHave: []string{"核集", "cpuParts"},
		},
	}

	for _, testCase := range cases {
		block, ok := docCommentAbove(testCase.marker, testCase.source)
		if !ok {
			t.Fatalf("%s：找不到 %q —— 原因码被改名或文案表被重排，这条守卫必须跟着改，不能让它空转",
				testCase.name, testCase.marker)
		}
		for _, want := range testCase.mustHave {
			if !strings.Contains(block, want) {
				t.Errorf("%s：文案里没有 %q，方向就不完整：\n%s", testCase.name, want, block)
			}
		}
		for _, banned := range testCase.mustNotHave {
			if strings.Contains(block, banned) {
				t.Errorf("%s：文案里出现了 %q —— 它指的是已删除的判据（BL16 否掉了 cpuParts 核对，\n"+
					"代码只剩「可用 ≤ 配置」这一个方向），提到它会让运维去查一条永远不会报的缺口：\n%s",
					testCase.name, banned, block)
			}
		}
	}
}

// docCommentAbove 取出 marker 那一行，连同它上方紧邻的注释行（`//` 开头）。
//
// 只取紧邻的连续注释块，而不是整个文件：整个文件里别的注释可能合法地提到 cpuParts
// （例如某条缺口解释自己是拿 cpu.cpuParts 判的），整文件匹配会让这条守卫误报，
// 于是下一个人把它删掉。作用域必须正好是「这条原因码的文案」。
func docCommentAbove(marker, source string) (string, bool) {
	lines := strings.Split(source, "\n")
	at := -1
	for i, line := range lines {
		if strings.Contains(line, marker) {
			at = i
			break
		}
	}
	if at < 0 {
		return "", false
	}
	block := []string{strings.TrimSpace(lines[at])}
	for i := at - 1; i >= 0; i-- {
		trimmed := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(trimmed, "//") {
			break
		}
		block = append([]string{trimmed}, block...)
	}
	return strings.Join(block, "\n"), true
}
