package main

import (
	"os"
	"strings"
	"testing"
)

// 准入清单的机械部分：文档里必须留着这五问，且每条判据文件都在总账里有编号。
//
// 为什么把「文档」也钉进测试：这份清单是这 19 轮里最贵的产出（四类失败各对应一问），
// 而文档最容易被「下次重构顺手删掉」。钉住标题，比指望人记得更可靠。
func TestJudgementAdmissionChecklistStaysInTheLedger(t *testing.T) {
	raw, err := os.ReadFile("../../../docs/DEFECT-LEDGER.md")
	if err != nil {
		t.Skip("读不到总账，跳过")
	}
	text := string(raw)
	for _, heading := range []string{
		"## 判据准入清单",
		"### 一问：它依赖的字段真的被采集吗？",
		"### 二问：它依赖的关系是不变量，还是可变语义？",
		"### 三问：它在诚实样本上会不会误报？",
		"### 四问：它真的接进链路了吗？",
		"### 五问：它有真实路径能产生吗？",
		"### 附带一条：它该扣分还是只记缺口？",
	} {
		if !strings.Contains(text, heading) {
			t.Errorf("总账里缺了准入清单的一节：%q", heading)
		}
	}
	// 12 条判据都要在总表里有编号行。
	for _, id := range []string{
		"BL1", "BL2", "BL3", "BL4", "BL5", "BL6",
		"BL7", "BL8", "BL9", "BL10", "BL11", "BL12",
	} {
		if !strings.Contains(text, "| "+id+" |") {
			t.Errorf("总账总表里缺 %s 这一行", id)
		}
	}
}
