package main

// 通道十（time.consistency）的状态回归。
//
// 真机锚点取自报告 f650cd7f（NE2213，2026-12-16）：buildTime 2026-07-08T00:00:00Z、
// 五个分区同日、补丁 2026-07-05、uptime「5 天 14 小时 5 分钟」、bootCount 186。
// fixture 就是这份报告的时序原样，冲突用例每次只折一条轴——折分区、折补丁月、折启动窗，
// 三个方向各一个，unread / no-reference 各一个，坏形状的注一个。
import (
	"strings"
	"testing"
	"time"
)

// timeFixture 是 f650cd7f 的时序原样。
const (
	timeAnchorBuild      = "2026-07-08T00:00:00Z"
	timeAnchorPartitions = "system 2026-07-08 · vendor 2026-07-08 · product 2026-07-08 · odm 2026-07-08 · system_ext 2026-07-08"
	timeAnchorPatch      = "2026-07-05"
	timeAnchorUptime     = "5 天 14 小时 5 分钟"
	timeAnchorBoots      = "186"
)

// timeAnchorCaptured 是 f650cd7f 的采集时刻：构建后约 161 天。
var timeAnchorCaptured = time.Date(2026, 12, 16, 7, 46, 7, 0, time.UTC).UnixMilli()

func timeFixture(t *testing.T, captured int64, build, partitions, patch, uptime, boots string) surviveReport {
	t.Helper()
	parameters := []Parameter{}
	for _, pair := range [][2]string{
		{"system.buildTime", build},
		{"system.partitionBuildDates", partitions},
		{"system.patch", patch},
		{"system.uptime", uptime},
		{"system.bootCount", boots},
	} {
		if pair[1] == "" {
			continue
		}
		key := strings.SplitN(pair[0], ".", 2)[1]
		parameters = append(parameters, Parameter{Group: "system", Key: key, Label: key,
			Source: "fixture", Status: "AVAILABLE", Value: strPtr(pair[1])})
	}
	return surviveOf(parameters, "NE2213", captured)
}

func timeChannel(t *testing.T, report surviveReport) surviveChannel {
	t.Helper()
	for _, channel := range report.Channels {
		if channel.Key == "time.consistency" {
			return channel
		}
	}
	t.Fatal("报告里没有 time.consistency 通道")
	return surviveChannel{}
}

func TestTimeConsistencyChannel(t *testing.T) {
	cases := []struct {
		name       string
		build      string
		partitions string
		patch      string
		uptime     string
		boots      string
		captured   int64
		want       string
		contains   string
	}{
		{
			name:       "真机锚点全过",
			build:      timeAnchorBuild,
			partitions: timeAnchorPartitions,
			patch:      timeAnchorPatch,
			uptime:     timeAnchorUptime,
			boots:      timeAnchorBoots,
			captured:   timeAnchorCaptured,
			want:       surviveAgree,
			contains:   "4 条时序交叉全部自洽",
		},
		{
			name:       "分区晚于构建加三十天",
			build:      timeAnchorBuild,
			partitions: "system 2026-07-08 · vendor 2026-12-01",
			patch:      timeAnchorPatch,
			uptime:     timeAnchorUptime,
			boots:      timeAnchorBoots,
			captured:   timeAnchorCaptured,
			want:       surviveConflict,
			contains:   "vendor 分区日期 2026-12-01 晚于构建日期 +30 天",
		},
		{
			name:       "补丁晚于构建四十五天以上",
			build:      timeAnchorBuild,
			partitions: timeAnchorPartitions,
			patch:      "2027-01-01",
			uptime:     timeAnchorUptime,
			boots:      timeAnchorBoots,
			captured:   timeAnchorCaptured,
			want:       surviveConflict,
			contains:   "晚于构建 2026-07-08 超过 45 天",
		},
		{
			// Pixel 6 实验台的形状：构建 2024-08-28 带 2024-09-05 补丁级。
			// Google 内部补丁级比公布早，月份粒度会误报，日粒度 45 天窗放行。
			name:       "内部补丁级跨月不误报",
			build:      "2024-08-28T00:00:00Z",
			partitions: "system 2024-08-28 · vendor 2024-08-28",
			patch:      "2024-09-05",
			uptime:     "100 天 0 小时 0 分钟",
			boots:      timeAnchorBoots,
			captured:   time.Date(2024, 12, 16, 0, 0, 0, 0, time.UTC).UnixMilli(),
			want:       surviveAgree,
			contains:   "4 条时序交叉全部自洽",
		},
		{
			// 蓝图 §2.2 的向量：旧补丁配新构建日期。2026-12-17 起 behind 窗降注记级——
			// EOL 停更设备是它的合法形状（MI 8 盲测集第一份误报），单独不定罪。
			name:       "旧补丁配新构建日期降注记级",
			build:      "2024-08-28T00:00:00Z",
			partitions: "system 2024-08-28 · vendor 2024-08-28",
			patch:      "2022-01-01",
			uptime:     "100 天 0 小时 0 分钟",
			boots:      timeAnchorBoots,
			captured:   time.Date(2024, 12, 16, 0, 0, 0, 0, time.UTC).UnixMilli(),
			want:       surviveAgree,
			contains:   "降注记级不定罪",
		},
		{
			// behind 窗漂移 + 分区窗违反：定罪的是分区窗，漂移照印在注里。
			name:       "漂移被分区窗佐证仍定罪",
			build:      "2024-08-28T00:00:00Z",
			partitions: "system 2024-08-28 · vendor 2025-06-01",
			patch:      "2022-01-01",
			uptime:     "100 天 0 小时 0 分钟",
			boots:      timeAnchorBoots,
			captured:   time.Date(2024, 12, 16, 0, 0, 0, 0, time.UTC).UnixMilli(),
			want:       surviveConflict,
			contains:   "vendor 分区日期 2025-06-01 晚于构建日期 +30 天",
		},
		{
			// MI 8 盲测集的形状（报告 bf27becf）：stock kernel 4.9，最后一枚补丁
			// 2020-12-01（EOL），构建 2021-10-28。四条交叉全过 + 漂移注记。
			name:       "MI 8 EOL 形状全过带注记",
			build:      "2021-10-28T07:01:40Z",
			partitions: "system 2021-10-28 · vendor 2021-10-28 · odm 2021-10-28 · boot 2021-10-28",
			patch:      "2020-12-01",
			uptime:     "1 天 3 小时 45 分钟",
			boots:      "58",
			captured:   time.Date(2026, 12, 17, 9, 59, 26, 0, time.UTC).UnixMilli(),
			want:       surviveAgree,
			contains:   "降注记级不定罪",
		},
		{
			name:       "构建晚于最后启动",
			build:      "2026-12-20T00:00:00Z",
			partitions: "system 2026-12-20",
			patch:      timeAnchorPatch,
			uptime:     "0 天 0 小时 5 分钟",
			boots:      timeAnchorBoots,
			captured:   timeAnchorCaptured,
			want:       surviveConflict,
			contains:   "晚于最后启动时刻",
		},
		{
			name:       "没有锚点记 unread",
			build:      "",
			partitions: timeAnchorPartitions,
			patch:      timeAnchorPatch,
			uptime:     timeAnchorUptime,
			boots:      timeAnchorBoots,
			captured:   timeAnchorCaptured,
			want:       surviveUnread,
			contains:   "system.buildTime 没读到",
		},
		{
			name:       "锚点解析不了记 unread",
			build:      "1797402756143",
			partitions: timeAnchorPartitions,
			patch:      timeAnchorPatch,
			uptime:     timeAnchorUptime,
			boots:      timeAnchorBoots,
			captured:   timeAnchorCaptured,
			want:       surviveUnread,
			contains:   "解析不了",
		},
		{
			name:       "只有锚点记 no-reference",
			build:      timeAnchorBuild,
			partitions: "",
			patch:      "",
			uptime:     "",
			boots:      "",
			captured:   timeAnchorCaptured,
			want:       surviveNoReference,
			contains:   "没有可交叉的对象",
		},
		{
			name:       "没有采集时刻时启动窗跳过并记注",
			build:      timeAnchorBuild,
			partitions: timeAnchorPartitions,
			patch:      timeAnchorPatch,
			uptime:     timeAnchorUptime,
			boots:      timeAnchorBoots,
			captured:   0,
			want:       surviveAgree,
			contains:   "启动窗没跑",
		},
		{
			name:       "坏形状进注不冒充违反",
			build:      timeAnchorBuild,
			partitions: "system 2026-07-08 · garbage row",
			patch:      timeAnchorPatch,
			uptime:     "5d 14h",
			boots:      "0",
			captured:   timeAnchorCaptured,
			want:       surviveAgree,
			contains:   "注：",
		},
	}
	for _, c := range cases {
		report := timeFixture(t, c.captured, c.build, c.partitions, c.patch, c.uptime, c.boots)
		channel := timeChannel(t, report)
		if channel.State != c.want {
			t.Errorf("%s：状态 = %q，想要 %q（detail=%s）", c.name, channel.State, c.want, channel.Detail)
		}
		if !strings.Contains(channel.Detail, c.contains) {
			t.Errorf("%s：detail 里没有 %q：\n%s", c.name, c.contains, channel.Detail)
		}
	}
}

// 通道十必须进缺口清单当 unread 时不抬 S：一条 unread 通道参与分母就是抬 S 的旧病。
func TestTimeConsistencyUnreadDoesNotRaiseS(t *testing.T) {
	report := timeFixture(t, timeAnchorCaptured, "", timeAnchorPartitions, timeAnchorPatch, timeAnchorUptime, timeAnchorBoots)
	channel := timeChannel(t, report)
	if channel.State != surviveUnread {
		t.Fatalf("状态 = %q，想要 unread", channel.State)
	}
	found := false
	for _, gap := range report.Gaps {
		if gap == "time.consistency" {
			found = true
		}
	}
	if !found {
		t.Fatalf("unread 必须进缺口清单，got %v", report.Gaps)
	}
}
