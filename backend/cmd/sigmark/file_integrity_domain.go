package main

// 文件长度与路径一致性（字段集 34）——线上格式的 Go 侧解析。
//
// App 侧现在上报**两段**：长度交叉校验（sizes）与 inode 域校验（domain），
// 用 `#` 分隔。`#` 不与两段内部的 `|` / `;` 冲突，也不会出现在绝对路径里
// （路径里可以有 `/`、`.`、`-`、`_`，但没有 `#`）。
//
// 为什么合成一条字段而不是两条：
//
//	字段集每加一个键，协议白名单、字典、上限、投影清单、契约断言五处都要改。
//	这两段回答的是同一个问题——「读到的对象是不是这个路径该有的那个」——
//	分成两条字段会让五处各多一次改动，而收益只是「它们能在库里分开查」。
//	真需要分开查时，`#` 前缀已经足够（`sizes=` / `domain=`）。

import (
	"strings"
)

// fileIntegritySizes 返回长度交叉校验那一段（不含 `sizes=` 前缀）。
//
// 兼容两种形态：带前缀的新格式，以及早期只有裸探针串的旧格式。
// 只写新格式会让今晚采到的那几份报告变成 unparseable——它们本来是有效的。
func fileIntegritySizes(raw string) string {
	if index := strings.Index(raw, "domain="); index >= 0 {
		head := strings.TrimSuffix(raw[:index], "#")
		return strings.TrimPrefix(head, "sizes=")
	}
	return strings.TrimPrefix(raw, "sizes=")
}

// fileIntegrityDomain 返回 inode 域那一段的工作视图。
//
// 结构：`procdev|vendordev|path:dev,path:dev,...`
type fileDomain struct {
	Present   bool
	Parsed    bool
	ProcDev   uint64
	VendorDev uint64
	Probes    []fileDomainProbe
}

type fileDomainProbe struct {
	Path string
	Dev  uint64
}

func parseFileDomain(raw string) fileDomain {
	index := strings.Index(raw, "domain=")
	if index < 0 {
		return fileDomain{}
	}
	body := strings.TrimSpace(raw[index+len("domain="):])
	if body == "" {
		// 带了 `domain=` 但后面是空的：探针失败。这是 Present 但不可解析。
		return fileDomain{Present: true}
	}
	parts := strings.Split(body, "|")
	if len(parts) != 3 {
		return fileDomain{Present: true}
	}
	procDev, err := hexUint(parts[0])
	if err != nil {
		return fileDomain{Present: true}
	}
	vendorDev, err := hexUint(parts[1])
	if err != nil {
		return fileDomain{Present: true}
	}
	out := fileDomain{Present: true, ProcDev: procDev, VendorDev: vendorDev}
	if strings.TrimSpace(parts[2]) != "" {
		for _, entry := range strings.Split(parts[2], ",") {
			path, devCell, ok := strings.Cut(entry, ":")
			if !ok || !strings.HasPrefix(path, "/") {
				return fileDomain{Present: true}
			}
			dev, err := hexUint(devCell)
			if err != nil {
				return fileDomain{Present: true}
			}
			out.Probes = append(out.Probes, fileDomainProbe{Path: path, Dev: dev})
		}
	}
	out.Parsed = true
	return out
}

// mismatches 返回不在 vendor 域里的探针。
//
// 三种都是问题，但只有 procfs 那一种能指名道姓：
//   - dev == VendorDev：正常；
//   - dev == ProcDev：被指向了 procfs；
//   - 其他：被指向了第三个文件系统（tmpfs 上的 memfd 最常见）。
func (d fileDomain) mismatches() []fileDomainProbe {
	out := []fileDomainProbe{}
	for _, probe := range d.Probes {
		if probe.Dev != d.VendorDev {
			out = append(out, probe)
		}
	}
	return out
}

// inProcfs 回答「有没有探针落在 procfs 域」——那是最严重的一种，因为 /proc 与
// /vendor 的 dev 在诚实设备上必然不同，重合只有一种解释。
func (d fileDomain) inProcfs() (string, bool) {
	for _, probe := range d.Probes {
		if probe.Dev == d.ProcDev && probe.Dev != d.VendorDev {
			return probe.Path, true
		}
	}
	return "", false
}

// fileIntegrityDomainFromRow 是 hardwareFactsLabel 用的入口。
func fileIntegrityDomainFromRow(row profileEvidence) fileDomain {
	if row.Status != "AVAILABLE" || strings.TrimSpace(row.Value) == "" {
		return fileDomain{}
	}
	return parseFileDomain(row.Value)
}

func hexUint(cell string) (uint64, error) {
	var value uint64
	if cell == "" {
		return 0, errEmptyHex
	}
	for _, c := range cell {
		value <<= 4
		switch {
		case c >= '0' && c <= '9':
			value |= uint64(c - '0')
		case c >= 'a' && c <= 'f':
			value |= uint64(c-'a') + 10
		default:
			return 0, errBadHex
		}
	}
	return value, nil
}

var (
	errEmptyHex = &hexError{"empty hex cell"}
	errBadHex   = &hexError{"invalid hex digit"}
)

type hexError struct{ msg string }

func (e *hexError) Error() string { return e.msg }
