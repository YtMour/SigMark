package main

// Direction B of the field-set release gate: tests only. The logic lives in
// fieldset_release_image.go because `deploycheck` uses it as supporting evidence for an
// image that predates the release block.

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestDeployedImageIsNotOlderThanFieldSetSources is the fallback leg. It answers a
// different question from direction A: A says "the running binary agrees with the source",
// B says "the image was built after the source last changed". It also covers the image that
// predates the release block, whose compiled-in field set cannot be asked for at all.
//
// Opt-in for the same reason as the deploy comparison: a checkout edited after the last
// build is the normal state of a working tree, and a check that reddens `go test ./...` for
// everyone gets deleted instead of fixed. `deploycheck` runs both legs.
func TestDeployedImageIsNotOlderThanFieldSetSources(t *testing.T) {
	if os.Getenv("SIGMARK_DEPLOY_CHECK") != "1" {
		t.Skip("跳过镜像时间检查：设置 SIGMARK_DEPLOY_CHECK=1 开启（发布前必跑），或直接跑 go run ./cmd/sigmark deploycheck")
	}
	image := strings.TrimSpace(os.Getenv("SIGMARK_DEPLOY_IMAGE"))
	if image == "" {
		image = "sigmark-lan-api:latest"
	}
	age := inspectImageAge(context.Background(), image)
	if age.Skipped != "" {
		t.Skipf("跳过镜像时间检查：%s", age.Skipped)
	}
	verdict := evaluateImageAge(age)
	if !verdict.Passed {
		t.Fatalf("部署镜像早于字段集源码。\n%s", verdict.String())
	}
	t.Logf("镜像时间检查通过：%s", verdict.Headline)
}

// TestImageOlderThanSourceFails is the negative direction, driven with fabricated times so
// it holds on every machine: a source touched after the image must fail and hand over the
// rebuild command.
func TestImageOlderThanSourceFails(t *testing.T) {
	built := time.Date(2026, 11, 26, 14, 27, 49, 0, time.UTC)
	edited := built.Add(20 * time.Hour)
	verdict := evaluateImageAge(imageAge{
		Image: "sigmark-lan-api:latest", Created: built,
		Source: "field_dictionary.go", SourceMod: edited,
	})
	if verdict.Passed {
		t.Fatal("源码比镜像新 20 小时却通过，正是字段集 28→29 那次漏检的形态")
	}
	message := verdict.String()
	if !strings.Contains(message, "--build") {
		t.Errorf("失败信息没有提醒必须 --build：\n%s", message)
	}
	if !strings.Contains(message, "field_dictionary.go") {
		t.Errorf("失败信息没有点名是哪个源码文件新：\n%s", message)
	}
}

// TestImageNewerThanSourcePasses keeps the fallback from crying wolf on a healthy deploy.
func TestImageNewerThanSourcePasses(t *testing.T) {
	built := time.Date(2026, 11, 27, 6, 38, 53, 0, time.UTC)
	verdict := evaluateImageAge(imageAge{
		Image: "sigmark-lan-api:latest", Created: built,
		Source: "field_dictionary.go", SourceMod: built.Add(-90 * time.Minute),
	})
	if !verdict.Passed {
		t.Fatalf("镜像比源码新却失败：\n%s", verdict.String())
	}
}

// TestFieldSetSourceListIsComplete catches a renamed source: the list is hand-maintained,
// and a name that no longer exists would silently weaken the check.
func TestFieldSetSourceListIsComplete(t *testing.T) {
	path, _, err := newestFieldSetSource()
	if err != nil {
		t.Fatalf("字段集源码清单里有读不到的文件：%v", err)
	}
	if path == "" {
		t.Fatal("没有找到任何字段集源码")
	}
	// field_dictionary.go holds latestFieldSet, so a list without it stops detecting the
	// exact move this gate exists for.
	// 清单从「文件名」改成「前缀族」之后，这里要验的是**族覆盖**而不是逐个文件存在：
	//   ① field_dictionary 必须在族里（latestFieldSet 在那里，漏了这条闸门就废了）；
	//   ② 每个族前缀都至少要命中一个真实存在的源文件（防拼错前缀导致静默零覆盖）。
	matched := false
	for _, prefix := range fieldSetSourcePrefixes {
		if prefix == "field_dictionary" {
			matched = true
		}
	}
	if !matched {
		t.Errorf("前缀族缺少 field_dictionary（latestFieldSet 在那里）；当前：%v", fieldSetSourcePrefixes)
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("读目录失败：%v", err)
	}
	for _, prefix := range fieldSetSourcePrefixes {
		hits := 0
		for _, entry := range entries {
			name := entry.Name()
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			if strings.HasPrefix(name, prefix) {
				hits++
			}
		}
		if hits == 0 {
			t.Errorf("前缀 %q 没有命中任何源文件——它要么拼错了，要么对应文件被改名，闸门正在空转", prefix)
		}
	}
}
