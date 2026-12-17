package main

// 通道十：时序一致性（time.consistency，零字段集抬升）。
//
// ## 为什么是第十条
//
// 蓝图 §2.2 的时间轴行是**唯一全开着**的向量：旧补丁配新构建日期、分区日期晚于构建日期，
// 以前没人看。字段全是已采集的（system.buildTime / system.partitionBuildDates / system.patch /
// system.uptime / system.bootCount），所以这条通道不抬字段集——它是十条里唯一不碰七处同改的。
//
// ## 四条交叉，各自问一件能独立证伪的事
//
//   - **分区窗**：每个分区构建日期 ≤ 构建日期 + 30 天（蓝图 §G9 拍的滑窗宽度，
//     没有实测分布，等真机样本再定）。分区比整包晚一个月以上 = 有人事后塞了分区。
//   - **补丁窗**：补丁与构建之间 ±45/180 天双窗（Pixel 6 真机误报改出来的形状，
//     见交叉二注释）。超前者 = 时间轴回溯，**定罪级**；超后者 = 旧补丁配新构建日期，
//     2026-12-17 MI 8 盲测误报后降**注记级**（EOL 停更设备是它的合法形状，
//     窗口单独分不出「ROM 换了」与「补丁停更了」，定罪要别的交叉佐证）。
//   - **启动窗**：构建时刻 ≤ 最后一次启动时刻 + 1 小时偏移。设备启动了一个「未来才建成」的
//     ROM，只有两种解释：时钟被拨回去做证据，或构建日期是编的。
//   - **量级**：bootCount 至少为 1。186 次开机配 0 次开机计数 impossible；读不出或 0
//     说明这一行是采集器写的垃圾。
//
// 四条都是纯读数交叉，不需要任何登记表——这也是它和通道九的分工：通道九问「器件是谁」，
// 这条问「时间轴有没有被人折过」。
//
// ## 状态口径
//
//   - buildTime 没读或解析不了 → unread：没有锚点，四条交叉一条都立不住；
//   - 有锚点但分区/补丁/uptime 全缺 → no-reference：只有一条日期，没有交叉对象；
//   - 任一条交叉违反 → conflict，detail 把违反项逐条列名；
//   - 全过 → agree，detail 报过了几条交叉。
//
// 解析不了的行（分区行坏、uptime 形状坏、bootCount 非整数）不冒充违反也不冒充通过：
// 它们进 detail 的「注」里，任何状态下都跟着印——坏形状是采集器的病，不是红方的罪，
// 但读者有权看见。
//
// ## capturedAt 为什么是变长参数
//
// 只有启动窗这一条需要采集时刻，其余九条通道都不需要。做成第三个必选参数就要逼二十处
// 测试调用点传 0；做成可选值，缺省 0 时启动窗自然跳过（记进注里），其余三条照跑。
import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	// timePartitionWindow 是分区允许晚于构建日期的滑窗宽度（蓝图 §G9：先拍 30 天）。
	timePartitionWindow = 30 * 24 * time.Hour
	// timeBootSkew 是「构建时刻 vs 最后启动时刻」的容忍偏移：时钟同步误差与分钟级采集延迟。
	timeBootSkew = time.Hour
	// timePatchAheadSlack / timePatchBehindSlack 是补丁窗的双边容忍：
	// 前者放 Google 内部补丁级比公布早的事实（45 天），后者放「一年没更新」的真机
	// （180 天）。超前者是回溯，超后者是旧补丁配新构建日期。
	timePatchAheadSlack  = 45 * 24 * time.Hour
	timePatchBehindSlack = 180 * 24 * time.Hour
)

var (
	// timePartitionRow 匹配 partitionBuildDates 的一行：名字 + 空格 + 日期。
	timePartitionRow = regexp.MustCompile(`^([a-z0-9_]{1,24}) (\d{4}-\d{2}-\d{2})$`)
	// timeUptimeText 匹配采集器的 uptime 写法（SystemCollector 的中文格式）。
	timeUptimeText = regexp.MustCompile(`^(\d+) 天 (\d+) 小时 (\d+) 分钟$`)
)

// parseTimeDate 解析 YYYY-MM-DD。长度先挡一道：time.Parse 对 19 位串也会给错误，
// 但先比长度能让「读到了别的东西」在注里说得更准。
func parseTimeDate(value string) (time.Time, bool) {
	if len(value) != 10 {
		return time.Time{}, false
	}
	parsed, err := time.Parse("2006-01-02", value)
	return parsed, err == nil
}

// parseTimeBuild 解析 system.buildTime（采集器写 RFC3339 UTC）。
func parseTimeBuild(value string) (time.Time, bool) {
	parsed, err := time.Parse(time.RFC3339, value)
	return parsed, err == nil
}

// parseTimeUptime 解析「5 天 14 小时 5 分钟」。
func parseTimeUptime(value string) (time.Duration, bool) {
	match := timeUptimeText.FindStringSubmatch(value)
	if match == nil {
		return 0, false
	}
	days, err1 := strconv.Atoi(match[1])
	hours, err2 := strconv.Atoi(match[2])
	minutes, err3 := strconv.Atoi(match[3])
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, false
	}
	return time.Duration(days)*24*time.Hour + time.Duration(hours)*time.Hour + time.Duration(minutes)*time.Minute, true
}

// surviveChannelTimeConsistency 是通道十。capturedAtMs 缺省 0 表示调用方没给采集时刻，
// 启动窗跳过并在注里说明。
func surviveChannelTimeConsistency(read surviveReader, capturedAtMs int64) surviveChannel {
	buildText := read("system.buildTime")
	build, buildOK := parseTimeBuild(buildText)
	switch {
	case buildText == "":
		return surviveChannel{"time.consistency", "时序一致性", layerTime, surviveUnread,
			"system.buildTime 没读到；没有锚点，四条时序交叉一条都立不住"}
	case !buildOK:
		return surviveChannel{"time.consistency", "时序一致性", layerTime, surviveUnread,
			"system.buildTime 解析不了：" + buildText}
	}
	buildDay := build.UTC().Truncate(24 * time.Hour)
	problems := []string{}
	notes := []string{}
	checked := 0

	// 交叉一：分区窗。
	if partitions := read("system.partitionBuildDates"); partitions != "" {
		parsed, bad := 0, 0
		for _, row := range strings.Split(partitions, " · ") {
			match := timePartitionRow.FindStringSubmatch(strings.TrimSpace(row))
			if match == nil {
				bad++
				continue
			}
			day, ok := parseTimeDate(match[2])
			if !ok {
				bad++
				continue
			}
			parsed++
			if day.After(buildDay.Add(timePartitionWindow)) {
				problems = append(problems, match[1]+" 分区日期 "+match[2]+" 晚于构建日期 +30 天")
			}
		}
		if parsed == 0 {
			notes = append(notes, strconv.Itoa(bad)+" 行分区日期解析不了，分区窗没跑")
		} else {
			checked++
		}
	}

	// 交叉二：补丁窗，两个方向各一条。
	//
	// 第一版写的是「补丁月 ≤ 构建月」，真机看板第一次响就打在 Pixel 6 实验台上：
	// 补丁 2024-09、构建 2024-08——**误报**。Google 的内部补丁级比公布早两到四周，
	// 八月底的构建带九月补丁级是完全合法的形状；月份粒度把这种合法形状判成了罪。
	// 改成日粒度双窗：补丁晚于构建 45 天以上 = 时间轴回溯或构建日期是编的。
	//
	// 第二幕（2026-12-17，MI 8 盲测集第一份误报）：behind 窗（构建晚于补丁 180 天以上）
	// 判了一台 **stock 未改装的 MI 8**——构建 2021-10-28 配补丁 2020-12-01。MI 8 最后一枚
	// 安全补丁就是 2020-12-01（EOL 设备），停更之后构建怎么漂都是合法形状。180 天窗隐含
	// 假设「设备持续更新补丁」，而这个假设窗口自己验证不了：「ROM 换了」与「补丁停更了」
	// 在这一个读数上长得一模一样。于是 behind 窗降**注记级**——漂移照印（读者有权看见），
	// 但单独不定罪；定罪要别的交叉佐证（分区窗 / 启动窗 / 量级）。ahead 窗不动：
	// EOL 形状把补丁冻在过去，永远不会触发它。
	if patchText := read("system.patch"); patchText != "" {
		patch, ok := parseTimeDate(patchText)
		if !ok {
			notes = append(notes, "补丁串解析不了："+patchText)
		} else {
			checked++
			switch diff := patch.Sub(buildDay); {
			case diff > timePatchAheadSlack:
				problems = append(problems, "补丁 "+patch.Format("2006-01-02")+
					" 晚于构建 "+build.Format("2006-01-02")+" 超过 45 天（时间轴回溯或构建日期是编的）")
			case buildDay.Sub(patch) > timePatchBehindSlack:
				notes = append(notes, "构建 "+build.Format("2006-01-02")+" 晚于补丁 "+
					patch.Format("2006-01-02")+" 超过 180 天——两种形状：ROM 换了或补丁停更（EOL 设备）；"+
					"这一扇窗单独分不出，降注记级不定罪，定罪要别的交叉佐证")
			}
		}
	}

	// 交叉三：启动窗。
	uptimeText := read("system.uptime")
	uptime, uptimeOK := parseTimeUptime(uptimeText)
	switch {
	case uptimeText != "" && capturedAtMs <= 0:
		notes = append(notes, "调用方没给采集时刻，启动窗没跑")
	case uptimeText == "":
		// uptime 缺失不算注：很多采集档就是没带它，缺它是常态不是病。
	case !uptimeOK:
		notes = append(notes, "uptime 形状解析不了："+uptimeText)
	default:
		checked++
		lastBoot := time.UnixMilli(capturedAtMs).Add(-uptime)
		if build.After(lastBoot.Add(timeBootSkew)) {
			problems = append(problems, "构建时刻 "+build.Format(time.RFC3339)+
				" 晚于最后启动时刻 "+lastBoot.UTC().Format(time.RFC3339))
		}
	}

	// 交叉四：量级。
	if bootText := read("system.bootCount"); bootText != "" {
		count, err := strconv.Atoi(bootText)
		if err != nil || count < 1 {
			notes = append(notes, "bootCount 量级不像话："+bootText)
		} else {
			checked++
		}
	}

	if checked == 0 {
		return surviveChannel{"time.consistency", "时序一致性", layerTime, surviveNoReference,
			timeDetail("只有构建日期 "+buildText+"，分区/补丁/uptime 都没有可交叉的对象", notes)}
	}
	if len(problems) > 0 {
		return surviveChannel{"time.consistency", "时序一致性", layerTime, surviveConflict,
			timeDetail(strings.Join(problems, "；"), notes)}
	}
	return surviveChannel{"time.consistency", "时序一致性", layerTime, surviveAgree,
		timeDetail(strconv.Itoa(checked)+" 条时序交叉全部自洽（分区窗 30 天 / 补丁窗 ahead 45 天定罪、behind 180 天注记 / 启动窗 / 量级）", notes)}
}

// timeDetail 把主句与注拼成一条 detail。注永远跟在后面，任何状态都印。
func timeDetail(main string, notes []string) string {
	if len(notes) == 0 {
		return main
	}
	return main + "；注：" + strings.Join(notes, "；")
}
