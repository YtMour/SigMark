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
var fieldSetSources = []string{
	"field_dictionary.go",
	"protocol.go",
	"score.go",
	"device_profile.go",
	"main.go",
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
	for _, name := range fieldSetSources {
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err != nil {
			return "", time.Time{}, fmt.Errorf("读取 %s 的修改时间失败：%w", path, err)
		}
		if info.ModTime().After(newest) {
			newestPath, newest = path, info.ModTime()
		}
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
