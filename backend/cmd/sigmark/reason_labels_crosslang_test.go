package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 后端能发出的每一个缺口原因码，前端都必须有一句中文。
//
// ## 为什么这条守卫写在 Go 侧
//
// 前端已有一条 `score-reason-labels.test.mjs` 检查同一件事，但它只能检查**前端自己**：
// 后端新加一个码，前端表里没有，那条测试照样绿。
//
// 反过来也一样：后端删了一个码，前端表里多留一条，没人会发现。
//
// 两份清单各自自洽、中间没人对账 —— 这是 I 类缺陷的共同形状。
// 而这一条**必须**在 Go 侧，因为只有这里能同时看到两侧：
// 前端的源文件就在同一个仓库里。
//
// ## 为什么读源文件而不是读构建产物
//
// 读构建产物要求先跑一次前端构建，而 `go test` 不该依赖它。
// 读源文件是纯文本匹配，够用且零依赖：要证的是「这个码在文案表里出现过」，
// 不是「它渲染成什么样」。
func TestEveryBackendReasonCodeHasAFrontendLabel(t *testing.T) {
	source := frontendScoreViewSource(t)

	// 后端所有能作为缺口 reason 出现的码。
	//
	// 这份清单与 score_unparseable_ram_test.go 的 undeterminedReasonVocabulary()
	// 是同一份东西的两种用法：那边测可达性，这边测跨语言覆盖。
	// 故意手写：从常量表反推会让「新增常量忘了登记」这件事再次隐身。
	codes := append(undeterminedFieldStates(), undeterminedBookkeepingReasons()...)
	// 闸门原因码也会出现在 undetermined[].reason 里。
	codes = append(codes,
		scoreUndecidedFieldSetTooOld,
		scoreUndecidedFieldSetNoEnvironment,
	)

	if len(codes) < 14 {
		t.Fatalf("清单只有 %d 条，明显不全", len(codes))
	}
	for _, code := range codes {
		// 匹配 `CODE:` 或 `'CODE'`（后者用于测试清单）。前者是文案表的写法。
		if !strings.Contains(source, code+":") && !strings.Contains(source, "'"+code+"'") {
			t.Errorf("后端会发出 %q，但 web/src/score-view.ts 里没有它的中文说明：\n"+
				"运维会在界面上看到原始码。补一条 reasonLabels[%q] 即可。", code, code)
		}
	}
}

// 反向：前端文案表里不许有后端永远不会发出的码。
//
// 多留一条的后果不是错，是**噪音**：它让人以为某个码还在用，
// 而实际上那条分支早就删了。清理时不敢删，因为不知道还有没有用。
func TestFrontendLabelsHaveNoOrphanCodes(t *testing.T) {
	source := frontendScoreViewSource(t)

	// 从文案表里抓出所有 `CODE: '...'` 形式的键（大写开头的那些）。
	block := source
	if start := strings.Index(source, "const reasonLabels"); start >= 0 {
		block = source[start:]
		if end := strings.Index(block, "};"); end > 0 {
			block = block[:end]
		}
	}
	known := map[string]bool{}
	for _, code := range append(undeterminedFieldStates(), undeterminedBookkeepingReasons()...) {
		known[code] = true
	}
	known[scoreUndecidedFieldSetTooOld] = true
	known[scoreUndecidedFieldSetNoEnvironment] = true
	// 这三个不是缺口原因，但确实在同一张表里：它们服务别的展示路径。
	for _, extra := range []string{"UNAVAILABLE", "RESTRICTED", "NOT_ARCHIVED", "ERROR",
		"field_set_too_old", "field_set_no_environment"} {
		known[extra] = true
	}

	orphans := []string{}
	for _, line := range strings.Split(block, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "//") || !strings.Contains(line, ":") {
			continue
		}
		name := strings.TrimSpace(strings.SplitN(line, ":", 2)[0])
		if name == "" || name[0] < 'A' || name[0] > 'Z' {
			continue // 小写键是闸门码，单独处理
		}
		if !known[name] {
			orphans = append(orphans, name)
		}
	}
	for _, name := range orphans {
		t.Errorf("前端文案表里有 %q，但后端不会发出这个码：可能是遗留的死文案", name)
	}
}

// frontendScoreViewSource 读前端的 score-view.ts。
//
// 路径从测试文件位置推：本包在 backend/cmd/sigmark，前端在 backend/web/src。
// 读不到就跳过并说明原因——CI 里只跑后端时不该因此失败，
// 但本地跑全量时这条守卫必须生效。
func frontendScoreViewSource(t *testing.T) string {
	t.Helper()
	// **读整个 score-view 家族，不只读 score-view.ts。**
	// 2026-12-09 把 651 行的 score-view.ts 按职责拆成 7 个文件（labels / format / sections /
	// authenticity / version / types + 入口）之后，reasonLabels 搬进了 score-view-labels.ts，
	// 而这里原来只读入口文件 → 守卫**静默变窄**成「入口文件里有没有这个码」，
	// 那是这条跨语言守卫第一次告红的真实原因。
	// 后来者还会继续拆，所以这里枚举**整个 score-view* 家族**。
	roots := []string{
		filepath.Join("..", "..", "web", "src"),
		filepath.Join("backend", "web", "src"),
	}
	for _, root := range roots {
		matches, err := filepath.Glob(filepath.Join(root, "score-view*.ts"))
		if err != nil || len(matches) == 0 {
			continue
		}
		var builder strings.Builder
		read := 0
		for _, path := range matches {
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			read++
			builder.Write(data)
			builder.WriteString("\n")
		}
		if read > 0 {
			return builder.String()
		}
	}
	t.Skip("找不到 web/src/score-view*.ts：跨语言守卫只在完整仓库里生效")
	return ""
}
