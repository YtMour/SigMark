package main

// Direction B of the field-set release gate, in non-test form so the `deploycheck` entry
// point can use it too. It answers the question direction A cannot for one shape of
// deployment: an image built before /readyz started reporting its compiled-in field set.
// Such a binary says only {"status":"ready"}, so its field set is unknowable from outside —
// the 2026-11-27 container looked exactly like that. Comparing the image build timestamp
// against the newest field-set-relevant source at least proves the image is older than the
// code, which is enough to say "rebuild" without inventing a number.
//
// This leg needs the docker CLI, so it degrades to a reported skip when docker is absent.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// fieldSetSources are the files whose movement makes a deployed image stale: the six
// backend places the field-set checklist pins, minus the app side (only backend sources
// change what the server binary accepts, and score.go/device_profile.go hold versions that
// must move with the field set).
// fieldSetSources 是「改了哪些文件必须重新发布镜像」的清单。
//
// ## 为什么从手写清单改成前缀族（2026-12-09）
//
// 这份清单原来手写五个文件名。同一天的重构把 score.go 拆成 8 个文件、
// device_profile.go 拆成 2 个、main.go 拆成 4 个——**清单立刻漏了 12 个新文件**，
// 而这条检查（镜像是否比源码旧）不会报错，它只是不再看那些文件。
// 手写文件清单的失效方式永远是「悄悄漏掉」，不是「报错」。
//
// 所以改成**前缀族**：只要文件名以这些前缀开头就算数。新增拆分出来的同族文件自动进视野，
// 不需要人记得回来加一行。代价是可能多算（例如 score_assembly.go 与判定无关也会被算进来），
// 但这个方向的错误是「多发布一次镜像」，而漏掉的方向是「拿旧镜像上线」——前者便宜。
var fieldSetSourcePrefixes = []string{
	"field_dictionary",
	"protocol",
	"score",            // score.go 与 score_*.go 全族（含 axis_* 之外的判定文件）
	"axis_declaration", // 声明轴：判据与字段集闸门都在这儿
	"device_profile",   // 画像标签与版本常量
	"main",             // 路由与 submit：字段集闸门在这里拒绝旧 App
}

type imageAge struct {
	Image     string
	Created   time.Time
	Source    string
	SourceMod time.Time
	Skipped   string
}

// sourceDir finds the package directory without assuming a working directory: `go test`
// runs with it as the CWD, while `go run ./cmd/sigmark deploycheck` is usually started from
// backend/ or the repo root. Getting this wrong would silently turn the leg into a skip.
func sourceDir() string {
	for _, candidate := range []string{".", "cmd" + string(os.PathSeparator) + "sigmark",
		"backend" + string(os.PathSeparator) + "cmd" + string(os.PathSeparator) + "sigmark"} {
		if _, err := os.Stat(filepath.Join(candidate, "field_dictionary.go")); err == nil {
			return candidate
		}
	}
	return "."
}

// newestFieldSetSource takes the newest mtime among the field-set sources. Git checkouts do
// not preserve mtime, so this is a "newer than the image" signal, not a provenance proof —
// which is exactly why it is the fallback and direction A is the primary verdict.
func newestFieldSetSource() (string, time.Time, error) {
	dir := sourceDir()
	var newestPath string
	var newest time.Time
	// 遍历包内所有源文件，按前缀族挑选：新拆出来的同族文件自动进视野。
	// 这段从「逐个 Stat 手写清单」改成「枚举 + 前缀匹配」的原因写在
	// fieldSetSourcePrefixes 的注释里——清单漏项不会报错，只会让检查变瞎。
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("读取目录 %s 失败：%w", dir, err)
	}
	scanned := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		matched := false
		for _, prefix := range fieldSetSourcePrefixes {
			if strings.HasPrefix(name, prefix) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		scanned++
		info, err := entry.Info()
		if err != nil {
			return "", time.Time{}, fmt.Errorf("读取 %s 的修改时间失败：%w", name, err)
		}
		if info.ModTime().After(newest) {
			newestPath, newest = filepath.Join(dir, name), info.ModTime()
		}
	}
	// 防御：族前缀若被改错（例如全部拼错），这里会立刻发现「一个文件都没匹配上」，
	// 而不是拿着零个文件的结论继续跑。
	if scanned == 0 {
		return "", time.Time{}, fmt.Errorf("没有任何源文件匹配字段集前缀族：检查 fieldSetSourcePrefixes 是否写错")
	}
	return newestPath, newest, nil
}

func inspectImageAge(ctx context.Context, image string) imageAge {
	age := imageAge{Image: image}
	if _, err := exec.LookPath("docker"); err != nil {
		age.Skipped = "找不到 docker 命令"
		return age
	}
	out, err := exec.CommandContext(ctx, "docker", "image", "inspect", image, "--format", "{{.Created}}").CombinedOutput()
	if err != nil {
		age.Skipped = fmt.Sprintf("docker image inspect %s 失败（%v）", image, err)
		return age
	}
	created, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(out)))
	if err != nil {
		age.Skipped = "无法解析镜像构建时间：" + strings.TrimSpace(string(out))
		return age
	}
	path, newest, err := newestFieldSetSource()
	if err != nil {
		age.Skipped = err.Error()
		return age
	}
	age.Created, age.Source, age.SourceMod = created, path, newest
	return age
}

// evaluateImageAge fails only when a field-set source is newer than the image. Equal or
// older passes: a rebuild that lands within the same second as the last edit is normal.
func evaluateImageAge(age imageAge) releaseVerdict {
	detail := []string{
		"镜像：" + age.Image,
		"镜像构建于：" + age.Created.UTC().Format(time.RFC3339),
		fmt.Sprintf("最新字段集源码：%s @ %s", age.Source, age.SourceMod.UTC().Format(time.RFC3339)),
	}
	if age.SourceMod.After(age.Created.Add(time.Second)) {
		return releaseVerdict{
			Headline: fmt.Sprintf("镜像比源码旧：%s 比镜像新 %s", age.Source,
				age.SourceMod.Sub(age.Created).Round(time.Second)),
			Detail: detail,
			Actions: []string{
				"重建镜像：" + rebuildCommand,
				"（docker compose up -d 不会重建镜像，必须带 --build）",
			},
		}
	}
	return releaseVerdict{
		Passed:   true,
		Headline: "镜像不早于字段集相关源码",
		Detail:   detail,
	}
}
