package main

import (
	"fmt"
	"strconv"
	"strings"
)

// 标签族的计算层：`profileSignals` 的十个证据面各成一个函数，这一层不表达顺序。
//
// ## 为什么按证据面拆
//
// 拆分前 `profileSignals` 是 159 行的一个函数：一张证据表、一个 eval 闭包、十个标签族，
// 全在同一层缩进里。行数不是主要问题——问题是**判据与顺序混在一起**。注册表与守卫
// 按 Code 取标签，标签的先后、Basis 行追加在哪个位置、证据行的排列，都是线缆契约，
// 却只能靠在一个 159 行的函数里数括号来确认「没人动过」。
//
// 现在这一层只回答「某个标签族怎么判」，不回答「标签排第几」。顺序只剩一处表达：
// device_profile.go 的 `profileSignals`，由 TestDeviceProfileLabelOrderAndVersion 按位置钉死。
//
// ## 为什么证据表仍然只有一张、且按值传
//
// 真伪轴、硬件轴、打分轴读的是同一张表，所以表只在入口建一次（含入口处那次扣除）。
// 拆函数不能把这件事拆散：各族只读表，不各自重建、也不各自扣除。map 是引用类型，
// 按值传不会复制内容，「同一张表」这个不变量仍然成立。

// signalFields 是一份归档报告的字段证据表，键是 group.key（拼法与 cluster.go 一致）。
type signalFields map[string]profileEvidence

// signalFieldsOf 建表：先扣除「文件不是它声称的那个」的读数，再按 group.key 落行。
//
// 扣除放在这里而不是每条轴里，是因为三条轴（真伪、硬件、打分）读同一张表——
// 在入口扣一次，三者才不会各自漏一处、各自说一套。这条规则原本写在 profileSignals
// 开头，拆分时跟着表走，语义与位置都没变。
func signalFieldsOf(parameters []Parameter) signalFields {
	parameters, _ = suppressProjectedKernelChannels(parameters)
	fields := make(signalFields, len(parameters))
	for _, p := range parameters {
		k := p.Group + "." + p.Key
		e := profileEvidence{Key: k, Status: p.Status, Source: p.Source, Reason: p.Reason, Errno: p.Errno}
		if p.Status == "AVAILABLE" && p.Value != nil {
			e.Value = strings.TrimSpace(*p.Value)
		}
		fields[k] = e
	}
	return fields
}

// row 取一行证据。没归档的通道补一行 NOT_ARCHIVED：**缺行**与**读了但失败**是两种缺口，
// 标签要把它们分开，所以这里不返回零值。
func (f signalFields) row(key string) profileEvidence {
	if v, ok := f[key]; ok {
		return v
	}
	return profileEvidence{Key: key, Status: "NOT_ARCHIVED"}
}

// eval 是通用判据：给定要读的通道与分类器，把读数汇总成一条标签。
//
// 分类器只回答三件事：hit（命中）、not_observed（明确否定）、其它（没结论）。
// 命中压过否定；只有**每一个**通道都明确否定才落 not_observed，否则停在 insufficient——
// 「少读了一个通道」不等于「没观察到」，这条区别是整套标签的语义基石。
func (f signalFields) eval(code string, keys []string, classify func(string) string) profileLabel {
	out := profileLabel{Code: code, State: "insufficient", Evidence: []profileEvidence{}}
	negative := 0
	for _, k := range keys {
		v, ok := f[k]
		if !ok {
			out.Evidence = append(out.Evidence, profileEvidence{Key: k, Status: "NOT_ARCHIVED"})
			continue
		}
		out.Evidence = append(out.Evidence, v)
		if v.Status != "AVAILABLE" || v.Value == "" || strings.EqualFold(v.Value, "unknown") {
			continue
		}
		switch classify(v.Value) {
		case "hit":
			out.State = "hit"
		case "not_observed":
			negative++
		}
	}
	if out.State != "hit" && negative == len(keys) {
		out.State = "not_observed"
	}
	return out
}

// signalVirtualBuildMarkers 认模拟器构建产物：AOSP 的 ranchu/goldfish、VirtualBox 的
// vbox86、旧镜像的 emulator，以及 sdk_gphone* 前缀。
func signalVirtualBuildMarkers(f signalFields) profileLabel {
	return f.eval("virtual_build_markers", []string{"cpu.hardware", "system.product", "system.device"}, func(s string) string {
		s = strings.ToLower(s)
		if s == "ranchu" || s == "goldfish" || s == "vbox86" || s == "emulator" || strings.HasPrefix(s, "sdk_gphone") {
			return "hit"
		}
		return "not_observed"
	})
}

// signalSelinuxPermissive 读 system.selinux，但 system.selinuxEvidence 说明这次读数
// 是推断出来的时候不算结论——把推断写在结论位上，比没有结论更糟。
//
// Basis 行在判定之后追加，位置与拆分前一致：它永远排在通道证据行后面，
// 消费方按 Basis 归因时看到的是「通道结论 + 它依据的那次推断」。
func signalSelinuxPermissive(f signalFields) profileLabel {
	basis, hasBasis := f["system.selinuxEvidence"]
	out := f.eval("selinux_permissive", []string{"system.selinux"}, func(s string) string {
		if strings.Contains(s, "推断") || (basis.Status == "AVAILABLE" &&
			(basis.Value == "inferred_mac" || basis.Value == "inferred_disabled")) {
			return "insufficient"
		}
		switch {
		case strings.HasPrefix(s, "Permissive"):
			return "hit"
		case strings.HasPrefix(s, "Enforcing"):
			return "not_observed"
		default:
			return "insufficient"
		}
	})
	if hasBasis {
		out.Evidence = append(out.Evidence, basis)
	}
	return out
}

// signalDebuggerAttachedClassify：Debug.isDebuggerConnected 报 是/否；TracerPid 是裸十进制，
// 0 表示没有调试器。解析不出来的读数是「没结论」，不是命中——一个乱码不能当成证据。
func signalDebuggerAttachedClassify(s string) string {
	switch s {
	case "是":
		return "hit"
	case "否":
		return "not_observed"
	}
	if n, err := strconv.Atoi(s); err == nil && strconv.Itoa(n) == s {
		if n == 0 {
			return "not_observed"
		}
		return "hit"
	}
	return "insufficient"
}

func signalDebuggerAttached(f signalFields) profileLabel {
	return f.eval("debugger_attached", []string{"app.debuggerConnected", "environment.tracerPid"}, signalDebuggerAttachedClassify)
}

// signalOrderedCodeClassify 给「有序观察码」用：这类通道只产出 none / one-or-more 两种码，
// 任何不是字面 "none" 的归档码都是正线索；缺行不算否定（缺行在 eval 里已经停下）。
func signalOrderedCodeClassify(s string) string {
	if s == "none" {
		return "not_observed"
	}
	return "hit"
}

func signalHookInjection(f signalFields) profileLabel {
	return f.eval("hook_injection", []string{"environment.hookSignals", "environment.rootMountHints"}, signalOrderedCodeClassify)
}

func signalRootManagerVisible(f signalFields) profileLabel {
	return f.eval("root_manager_visible", []string{"environment.rootManagerVisible"}, signalOrderedCodeClassify)
}

// signalMultiOpen：secondary/managed 是分身或工作资料，owner 是主用户。
// 别的取值（含新枚举）是没结论，不是否定。
func signalMultiOpen(f signalFields) profileLabel {
	return f.eval("multi_open", []string{"environment.userProfile"}, func(s string) string {
		switch s {
		case "secondary", "managed":
			return "hit"
		case "owner":
			return "not_observed"
		}
		return "insufficient"
	})
}

// signalRomVerification：verityMode 关闭/仅日志，或 buildDebuggable 开着，都是
// 「系统完整性没在校验」。enforcing/关闭 是明确否定，其它取值没结论。
func signalRomVerification(f signalFields) profileLabel {
	return f.eval("rom_verification", []string{"environment.verityMode", "environment.buildDebuggable"}, func(s string) string {
		switch s {
		case "disabled", "logging", "开启":
			return "hit"
		case "enforcing", "关闭":
			return "not_observed"
		}
		return "insufficient"
	})
}

// signalSoftwareDRM：L3 是软件 DRM（无硬件信任根），L1/L2 有硬件路径。
func signalSoftwareDRM(f signalFields) profileLabel {
	return f.eval("software_drm", []string{"environment.drmSecurityLevel"}, func(s string) string {
		switch s {
		case "L3":
			return "hit"
		case "L1", "L2":
			return "not_observed"
		}
		return "insufficient"
	})
}

// signalIdentityConflict 只在「同一声明的两次可读」之间判冲突，两次读可以共用同一来源。
// 部分一致不构成否定。
//
// A pair with one side readable and the other blank — where the field set *does* define
// both keys — is itself a finding. Without this, deleting one property made the pair look
// unreadable, the label fell to insufficient, and the report became indistinguishable from
// a clean one (measured: a confirmed 90/D disguise washed back to 100/A). 所以
// identity_asymmetry 这一行在命中之后追加，并且排在所有 pair 证据行之后——
// 消费方读到的永远是「先声明对，后不对称结论」。
func signalIdentityConflict(f signalFields) profileLabel {
	readIdentity := func(key string) string { return f.row(key).Value }
	identity := profileLabel{Code: "identity_conflict", State: "insufficient", Evidence: []profileEvidence{}}
	pairs := applicableIdentityPairs(readIdentity)
	for _, pair := range pairs {
		identity.Evidence = append(identity.Evidence, f.row(pair[0]), f.row(pair[1]))
	}
	compared, conflicts := compareAppIdentity(pairs, readIdentity)
	oneSided, pairsPresent := oneSidedIdentity(pairs, func(key string) (string, string) {
		evidence := f.row(key)
		return evidence.Value, evidence.Status
	})
	if len(oneSided) > 0 {
		identity.State = "hit"
		identity.Evidence = append(identity.Evidence, profileEvidence{
			Key:    "identity_asymmetry",
			Status: "AVAILABLE",
			Value:  fmt.Sprintf("%d 对身份读数只有一侧可读（共 %d 对在档）", len(oneSided), pairsPresent),
		})
	} else if len(conflicts) > 0 {
		identity.State = "hit"
	} else if compared == len(pairs) {
		identity.State = "not_observed"
	}
	return identity
}
