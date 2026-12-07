package main

// 文件长度交叉校验（字段集 34）。
//
// 抓的是一个很具体的失误：libc 在 `open()` 处换了内容，忘了改 `stat()` 报的 `st_size`。
// 于是同一个路径有两个长度——磁盘上那个真文件的长度，和实际读出来的字节数。
//
// 实测（Pixel 6，对方修复前）：
//
//	/vendor/etc/media_codecs_c2.xml              12975 → 12927
//	/vendor/etc/media_codecs_performance_c2.xml  17238 → 17190
//	/vendor/etc/vintf/manifest.xml                5033 → 4160
//	/vendor/etc/atrace/atrace_categories.txt      1919 →  626
//
// 修复后归零。所以它**不是永久判据**，而是「改内容没改元数据」这个特定失误的探测器。
// 这句话必须写进代码，否则下一个人会以为它失效了就是坏了。
//
// 设计输入见 本地专题文档 file-integrity.md（不进版本库）。本文只记实现取舍。

import (
	"strconv"
	"strings"
)

const (
	fileIntegrityParameter = "environment.fileIntegrity"
	fileIntegrityMaxLen    = 4096
	// path|dev|ino|statsize|readbytes|refdev
	fileIntegrityFieldCount = 6
)

// fileProbe 是一个探针的完整快照。
type fileProbe struct {
	Path      string
	Dev       uint64
	Ino       uint64
	StatSize  uint64
	ReadBytes uint64
	RefDev    uint64
}

// fileIntegrityReading 与内核身份那条同构：Present 与 Parsed 分开，
// 「没带」与「带了但读不懂」必须能分开，后者要记缺口、绝不能当成通过。
type fileIntegrityReading struct {
	Present bool
	Parsed  bool
	Probes  []fileProbe
}

func parseFileIntegrity(raw string) fileIntegrityReading {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fileIntegrityReading{}
	}
	// 新格式是 sizes=...#domain=...。这里只取 sizes 段做长度判定，
	// domain 段由 fileDomain 单独解析（两者口径不同，混在一起会把两类问题糊成一种）。
	raw = fileIntegritySizes(raw)
	out := fileIntegrityReading{Present: true}
	for _, entry := range strings.Split(raw, ";") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		fields := strings.Split(entry, "|")
		if len(fields) != fileIntegrityFieldCount {
			return fileIntegrityReading{Present: true}
		}
		if !strings.HasPrefix(fields[0], "/") {
			return fileIntegrityReading{Present: true}
		}
		numbers := make([]uint64, 5)
		for i, cell := range fields[1:] {
			value, err := strconv.ParseUint(cell, 16, 64)
			if err != nil {
				return fileIntegrityReading{Present: true}
			}
			numbers[i] = value
		}
		out.Probes = append(out.Probes, fileProbe{
			Path: fields[0], Dev: numbers[0], Ino: numbers[1],
			StatSize: numbers[2], ReadBytes: numbers[3], RefDev: numbers[4],
		})
	}
	out.Parsed = len(out.Probes) > 0
	return out
}

// fileIntegrityOf 从参数里取出这条证据。
func fileIntegrityOf(parameters []Parameter) fileIntegrityReading {
	for _, p := range parameters {
		if p.Group != "environment" || p.Key != "fileIntegrity" {
			continue
		}
		if p.Status != "AVAILABLE" || p.Value == nil {
			return fileIntegrityReading{Present: true}
		}
		return parseFileIntegrity(*p.Value)
	}
	return fileIntegrityReading{}
}

// fileIntegrityFromRow 是 hardwareFactsLabel 用的入口（它拿到的是证据行）。
func fileIntegrityFromRow(row profileEvidence) fileIntegrityReading {
	switch {
	case row.Status == "" || row.Status == "NOT_ARCHIVED":
		return fileIntegrityReading{}
	case row.Status != "AVAILABLE" || strings.TrimSpace(row.Value) == "":
		return fileIntegrityReading{Present: true}
	}
	return parseFileIntegrity(row.Value)
}

// verdict 判断一个探针。
//
// 顺序固定，两次采集输出一致；而且**读失败不是 mismatch**——
// 那条规则不在这个函数里，它在上游：读失败根本不产生探针。
// 若为了「完整性」在读失败时编一条 0 字节的探针，就会把「系统拒绝」说成「有人换了文件」。
func (p fileProbe) verdict() (bool, string) {
	// stat 与 read 两侧不一致：读到的不是 stat 描述的那个对象。
	if p.StatSize != p.ReadBytes {
		return false, "content_size_mismatch"
	}
	// 探针与它所在目录不在同一个文件系统：这个路径被指向了别处。
	if p.Dev != p.RefDev {
		return false, "foreign_filesystem"
	}
	return true, ""
}

// mismatches 列出所有判定失败的探针，顺序即线上顺序。
func (r fileIntegrityReading) mismatches() []fileProbe {
	out := []fileProbe{}
	for _, probe := range r.Probes {
		if ok, _ := probe.verdict(); !ok {
			out = append(out, probe)
		}
	}
	return out
}
