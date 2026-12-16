package main

import (
	"strings"
	"testing"
)

// 内核通道文件身份（字段集 32）的测试。
//
// 这一组的核心不是「解析对不对」，而是**四种失败必须能分开**：
// 没带、带了但是空的、带了但解析不了、带了但文件身份对不上。
// 四者在前端页面上都是「没有内核证据」，但修法完全不同：
// 第一种要升级 App，第二种要修探针，第三种要修序列化，第四种是红方动手了。
// 把它们压成一种，等于把「有人换了内核的答案」读成「这台机器老了」。

// kernelProvenanceSample 拼一条线上格式的探针。
// dev/ino 用十六进制，link 放在最后一个字段（它自己可能含冒号和斜杠）。
func kernelProvenanceSample(path string, fdDev, fdIno, size, blocks, statDev, statIno, fsDev uint64) string {
	hex := func(v uint64) string {
		const digits = "0123456789abcdef"
		if v == 0 {
			return "0"
		}
		out := ""
		for v > 0 {
			out = string(digits[v%16]) + out
			v /= 16
		}
		return out
	}
	return strings.Join([]string{path, hex(fdDev), hex(fdIno), hex(size), hex(blocks),
		hex(statDev), hex(statIno), hex(fsDev)}, "|")
}

// 真机的形状：procfs 的 dev 是 13，sysfs 是 14；procfs 的 size 恒为 0，sysfs 是 4096；
// 两者都不占数据块。这几个数不是编的，是在 Pixel 6 与 OnePlus NE2213 上 stat 出来的。
const (
	realProcDev = uint64(13)
	realSysDev  = uint64(14)
)

func honestCpuinfo() string {
	return kernelProvenanceSample("/proc/cpuinfo", realProcDev, 4026532001, 0, 0, realProcDev, 4026532001, realProcDev)
}

func honestMeminfo() string {
	return kernelProvenanceSample("/proc/meminfo", realProcDev, 4026532005, 0, 0, realProcDev, 4026532005, realProcDev)
}

func honestCapacity(n string) string {
	return kernelProvenanceSample("/sys/devices/system/cpu/cpu"+n+"/cpu_capacity", realSysDev, 31877, 4096, 0, realSysDev, 31877, realSysDev)
}

func honestProvenance() string {
	return strings.Join([]string{honestCpuinfo(), honestCapacity("0"), honestCapacity("4"), honestMeminfo()}, ";")
}

func TestKernelProvenanceHonestCapturePasses(t *testing.T) {
	parsed := parseKernelProvenance(honestProvenance())
	if !parsed.Present || !parsed.Parsed {
		t.Fatalf("诚实样本应当可解析：%+v", parsed)
	}
	if len(parsed.Probes) != 4 {
		t.Fatalf("探针数 = %d，应为 4", len(parsed.Probes))
	}
	if bad := parsed.projected(); len(bad) != 0 {
		for _, probe := range bad {
			t.Logf("误判：%s → %s", probe.Path, probe.Basis())
		}
		t.Fatalf("诚实样本被判成投影：%d 个", len(bad))
	}
}

// 每一条判定规则都要有一条能单独触发它的样本。
// 少一条就等于少一个红方可以沉默下去的遗漏点。
func TestKernelProvenanceEachRuleFires(t *testing.T) {
	cases := []struct {
		name  string
		probe string
		basis string
	}{
		{"路径与 fd 不是同一对象", kernelProvenanceSample("/proc/cpuinfo", realProcDev, 999, 0, 0, realProcDev, 4026532001, realProcDev), "fd_stat_disagree"},
		{"落在别的文件系统", kernelProvenanceSample("/proc/cpuinfo", 0x1f, 4026532001, 0, 0, 0x1f, 4026532001, realProcDev), "foreign_filesystem"},
		{"占了数据块", kernelProvenanceSample("/proc/cpuinfo", realProcDev, 4026532001, 0, 8, realProcDev, 4026532001, realProcDev), "allocated_blocks"},
		{"procfs 却有长度", kernelProvenanceSample("/proc/cpuinfo", realProcDev, 4026532001, 1234, 0, realProcDev, 4026532001, realProcDev), "proc_size"},
	}
	for _, c := range cases {
		parsed := parseKernelProvenance(c.probe)
		bad := parsed.projected()
		if len(bad) != 1 {
			t.Fatalf("%s：投影探针数 = %d，应为 1", c.name, len(bad))
		}
		if got := bad[0].Basis(); got != c.basis {
			t.Fatalf("%s：原因 = %q，应为 %q", c.name, got, c.basis)
		}
	}
}

// sysfs 的 size 不是 0（本例 4096），所以 proc_size 那条规则不能套到它头上。
// 套错了会把每一台诚实设备都判成投影——这是最坏的一种误判：全体报红。
//
// 注意 dev 这条是**参照锚定**的：判定只说「fd 与同文件系统的参照目录共享 dev」，
// 不预设 sysfs 必须是 14。预设具体数字会让未知内核版本（dev 编号变了）的诚实设备报红，
// 而红方只要跟着换一个数字就能过。锚定参照目录则要求红方连参照目录一起编。
func TestKernelProvenanceSysfsSizeIsNotProcSize(t *testing.T) {
	parsed := parseKernelProvenance(honestCapacity("7"))
	if bad := parsed.projected(); len(bad) != 0 {
		t.Fatalf("sysfs 的 4096 字节被当成 procfs 的长度异常：%s", bad[0].Basis())
	}
	// 真投影：内容可以完美，但 fstat 报的是 memfd 的 ino，stat(path) 报的还是 sysfs 的。
	projected := parseKernelProvenance(kernelProvenanceSample("/sys/devices/system/cpu/cpu0/cpu_capacity",
		realSysDev, 999, 4096, 8, realSysDev, 31877, realSysDev))
	bad := projected.projected()
	if len(bad) != 1 {
		t.Fatalf("memfd 支撑的 sysfs 未被识别：%+v", projected)
	}
	if bad[0].Basis() != "fd_stat_disagree" {
		t.Fatalf("原因 = %q，应为 fd_stat_disagree", bad[0].Basis())
	}
}

// 真机抓到的一条不一致载荷（OnePlus NE2213，2026-12-03 起 13/17 份采集同形状）。
//
// 当年它被读成「装了 libc 投影的 ROM」钉成固定样本：
//
//	procfs 探针   fd(dev=1, size=0x768, blocks=8)  vs  stat(path)(dev=0xd, size=0)
//	sysfs 探针    fd(dev=1, ino=0x8ba)             vs  stat(path)(dev=0xe, ino=0x7c85)
//
// 2026-12-15 语料校准重读：dev=1 不是 tmpfs 而是 rootfs；13 份采集每次五条探针的
// fd 落在**连续** inode（4c4-4c8 → 4d9-4dd → 8b9-8bd），size 逐条等于真实内容长度
// （capacity 4/4/5 字节、meminfo 0x50a），stat 侧全是真伪文件——这是把伪文件读物化成
// rootfs 小文件的 **open 侧缓存层**，不是钩子：内容没被换过，只是 open 被缓存服务着。
// 分类见 kernelProbe.fdOnlyDisagreement；身份类对照样本见 adversarialProjectedProvenance。
//
// 它同时也是协议层的回归样本：这条值必须能过 kernelProvenanceWire，
// 否则整份报告会在上传时被 400 拒掉，而现场看起来只是「采集失败」。
const realProjectedProvenance = `/proc/cpuinfo|1|8b9|768|8|13|f00000a1|13;` +
	`/sys/devices/system/cpu/cpu0/cpu_capacity|1|8ba|4|8|14|7c85|14;` +
	`/sys/devices/system/cpu/cpu4/cpu_capacity|1|8bb|4|8|14|7c89|14;` +
	`/sys/devices/system/cpu/cpu7/cpu_capacity|1|8bc|5|8|14|7c8c|14;` +
	`/proc/meminfo|1|8bd|50a|8|13|f00000a5|13`

// 身份类投影（2026-12-15 语料校准后的对照形状）：fd 与 stat 一致、同属外来文件系统。
// realProjectedProvenance 逐字是 NE2213 的 open 侧缓存类形状（stat 侧真伪文件），
// 两者以前长得一样，是这条分类把「缓存层物化读」与「钩子服务假内容」分开的。
const adversarialProjectedProvenance = `/proc/cpuinfo|1|8b9|768|8|1|8e9|13;` +
	`/sys/devices/system/cpu/cpu0/cpu_capacity|1|8ba|4|8|1|8ea|14;` +
	`/sys/devices/system/cpu/cpu4/cpu_capacity|1|8bb|4|8|1|8eb|14;` +
	`/sys/devices/system/cpu/cpu7/cpu_capacity|1|8bc|5|8|1|8ec|14;` +
	`/proc/meminfo|1|8bd|50a|8|1|8ed|13`

func TestKernelProvenanceRealProjectedPayloadIsValidOnTheWire(t *testing.T) {
	value := realProjectedProvenance
	row := Parameter{Group: "environment", Key: "kernelProvenance", Label: "内核通道文件身份",
		Source: "Os.open + Os.fstat + Os.stat（同源参照目录）", Status: "AVAILABLE", Value: &value}
	if !row.valid(4, 32) {
		t.Fatal("真机载荷过不了字段集 32 的校验：现场表现就是「一直上传失败」")
	}
	if row.valid(4, 31) {
		t.Fatal("字段集 31 不该接受字段集 32 才有的键")
	}
}

func TestKernelProvenanceRealProjectedPayloadIsCaught(t *testing.T) {
	parsed := parseKernelProvenance(realProjectedProvenance)
	if !parsed.Parsed || len(parsed.Probes) != 5 {
		t.Fatalf("真机载荷应当解析出 5 组探针：%+v", parsed)
	}
	bad := parsed.projected()
	if len(bad) != 5 {
		t.Fatalf("五组探针全部落在 tmpfs 上，应当全部判为投影，实际 %d 组", len(bad))
	}
	// 每一组都必须给出具体原因，而不是一个笼统的「不对」。
	for _, probe := range bad {
		if probe.Basis() == "" {
			t.Fatalf("%s 没有给出原因", probe.Path)
		}
	}
}

func TestKernelProvenanceMissingIsNotAGap(t *testing.T) {
	// 空串 = 旧报告没这个字段。Present 必须是 false：
	// 把它当成「带了但读不到」会给字段集 31 及以前的每一份报告凭空加一条缺口。
	parsed := parseKernelProvenance("   ")
	if parsed.Present || parsed.Parsed {
		t.Fatalf("空值不该算 Present：%+v", parsed)
	}
}

func TestKernelProvenanceGarbageIsPresentButUnparsed(t *testing.T) {
	cases := []string{
		"not-a-probe",
		"/proc/cpuinfo|13|4026532001", // 字段不够
		"/proc/cpuinfo|zz|4026532001|0|0|13|1|13|/proc/cpuinfo", // 数字不是十六进制
		"relative/path|13|1|0|0|13|1|13|relative/path",          // 不是绝对路径
	}
	for _, raw := range cases {
		parsed := parseKernelProvenance(raw)
		if !parsed.Present {
			t.Fatalf("%q 应当算 Present（带了这个字段）", raw)
		}
		if parsed.Parsed {
			t.Fatalf("%q 不该被当成解析成功：半份身份证据比没有更糟", raw)
		}
	}
}

func TestKernelProvenanceSuppressionOnlyTouchesDependents(t *testing.T) {
	parameters := []Parameter{
		{Group: "environment", Key: "kernelProvenance", Status: "AVAILABLE", Value: strPtr(
			strings.Join([]string{
				kernelProvenanceSample("/proc/cpuinfo", realProcDev, 111, 0, 0, realProcDev, 4026532001, realProcDev),
				honestMeminfo(),
			}, ";"))},
		{Group: "cpu", Key: "cpuParts", Status: "AVAILABLE", Value: strPtr("0x41:0xd46×4")},
		{Group: "cpu", Key: "cpuInfo", Status: "AVAILABLE", Value: strPtr("part 0xd46")},
		{Group: "memory", Key: "cmaTotal", Status: "AVAILABLE", Value: strPtr("448 MiB")},
		{Group: "cpu", Key: "cores", Status: "AVAILABLE", Value: strPtr("8")},
	}
	out, projected := suppressProjectedKernelChannels(parameters)
	if len(projected) != 1 {
		t.Fatalf("投影探针数 = %d，应为 1", len(projected))
	}
	byKey := map[string]Parameter{}
	for _, p := range out {
		byKey[p.Group+"."+p.Key] = p
	}
	for _, key := range []string{"cpu.cpuParts", "cpu.cpuInfo"} {
		if byKey[key].Status != "UNAVAILABLE" || byKey[key].Value != nil {
			t.Fatalf("%s 应被降级成未读：%+v", key, byKey[key])
		}
		if !strings.Contains(byKey[key].Note, "/proc/cpuinfo") {
			t.Fatalf("%s 的说明该点名是哪个文件：%q", key, byKey[key].Note)
		}
	}
	// meminfo 是诚实的，所以它的下游一项都不许动。
	if byKey["memory.cmaTotal"].Status != "AVAILABLE" {
		t.Fatal("没被投影的文件不该连带降级它的下游")
	}
	if byKey["cpu.cores"].Status != "AVAILABLE" {
		t.Fatal("无关参数被改了")
	}
	// 幂等：第二次调用不能再改动任何东西（两条轴会各调一次）。
	again, _ := suppressProjectedKernelChannels(out)
	for _, p := range again {
		if p.Status != byKey[p.Group+"."+p.Key].Status {
			t.Fatalf("第二次调用改动了 %s.%s", p.Group, p.Key)
		}
	}
	// 不得修改调用方的切片：同一份参数会被多个轴同时读过。
	if parameters[0].Status != "AVAILABLE" || byKey["cpu.cpuParts"].Status == parameters[1].Status {
		t.Fatal("suppressProjectedKernelChannels 改动了入参")
	}
}

func TestKernelProvenanceSuppressionKeepsRealFailures(t *testing.T) {
	// 本来就没读到的项不该被改写成「被投影」：那会把「系统拒绝」说成「有人动手」。
	parameters := []Parameter{
		{Group: "environment", Key: "kernelProvenance", Status: "AVAILABLE", Value: strPtr(
			kernelProvenanceSample("/proc/cpuinfo", realProcDev, 111, 0, 0, realProcDev, 4026532001, realProcDev))},
		{Group: "cpu", Key: "cpuParts", Status: "RESTRICTED", Reason: "ACCESS_DENIED"},
	}
	out, _ := suppressProjectedKernelChannels(parameters)
	for _, p := range out {
		if p.Key == "cpuParts" && (p.Status != "RESTRICTED" || p.Reason != "ACCESS_DENIED") {
			t.Fatalf("真实的读取失败被覆盖了：%+v", p)
		}
	}
}

func TestHardwareFactsKernelProjectionChannel(t *testing.T) {
	base := func(provenance string) map[string]string {
		values := map[string]string{
			"memory.totalRam": "7.44 GiB", "memory.physicalRam": "7.43 GiB", "memory.kernelMemTotal": "7.44 GiB",
			"system.socModel": "Tensor", "cpu.cpuParts": "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2",
			"runtime.glesRenderer": "Mali-G78", "system.device": "oriole",
			"environment.overlayDeviceCodename": "oriole",
			"cpu.cpuCapacity":                   "160/498/1024", "memory.cmaTotal": "652 MiB",
		}
		if provenance != "" {
			values[kernelProvenanceParameter] = provenance
		}
		return values
	}

	// 诚实：多一条 confirmed，状态仍是 not_observed。
	honest := factsFrom(base(honestProvenance()))
	if honest.State != "not_observed" || !containsString(honest.Basis, "kernel_projection") {
		t.Fatalf("诚实样本 = %+v，basis 里应有一条 kernel_projection", honest)
	}

	// 投影：整体必须落到 hit，而且 basis 要能指名是它。
	// 2026-12-15 语料校准后不一致分两类：身份类（fd/stat 至少一侧外来）才算投影；
	// open 侧缓存类（NE2213 形状）走 probe_failed，见下面 flake 用例。
	projected := factsFrom(base(strings.Join([]string{
		kernelProvenanceSample("/proc/cpuinfo", 1, 111, 2048, 4, 1, 111, 13),
		honestCapacity("0"), honestCapacity("4"),
		kernelProvenanceSample("/proc/meminfo", 1, 222, 4096, 8, 1, 222, 13),
	}, ";")))
	if projected.State != "hit" || !containsString(projected.Basis, "kernel_projection") {
		t.Fatalf("投影样本 = %+v", projected)
	}

	// 缓存类（NE2213 真实形状：fd 落 rootfs 连续 inode、stat 侧真伪文件）：
	// 不判 hit，落 probe_failed 缺口（重采可能有用）。
	flake := factsFrom(base(strings.Join([]string{
		kernelProvenanceSample("/proc/cpuinfo", 1, 0x4c4, 768, 8, 13, 0xf00000a1, 13),
		honestCapacity("0"), honestCapacity("4"), honestMeminfo(),
	}, ";")))
	if flake.State != "not_observed" || !containsString(flake.Basis, "probe_failed:"+kernelProvenanceParameter) {
		t.Fatalf("缓存类样本 = %+v", flake)
	}

	// 没带：与加这条通道之前逐字一致——旧报告不该因为新增一条检测而变。
	legacy := factsFrom(base(""))
	if containsString(legacy.Basis, "kernel_projection") {
		t.Fatalf("旧报告被补了一条它当年不存在的通道：%v", legacy.Basis)
	}
	if legacy.State != "not_observed" {
		t.Fatalf("旧报告状态被改动：%+v", legacy)
	}

	// 带了但解析不了：记成缺口，绝不能当成通过。
	broken := factsFrom(base("garbage"))
	if broken.State != "not_observed" || !containsString(broken.Basis, unparseableBasisPrefix+kernelProvenanceParameter) {
		t.Fatalf("坏数据样本 = %+v", broken)
	}
}

// honestPixel6 是一台**自己承认自己是谁**的 Pixel 6：所有硬件通道互相一致。
// 用它而不是 pixel6Evidence，是因为后者本身就带着一条 foreign_profile 匹配，
// 那条会先占掉压档名额，让本用例测不到投影这条分支。
func honestPixel6() (map[string]string, map[string]string) {
	values := map[string]string{
		"system.model": "Pixel 6", "system.device": "oriole", "system.socModel": "gs101",
		"system.api": "34", "system.hardwareSku": "GR1YH",
		"cpu.cpuParts":         "0x41:0xd05×4 / 0x41:0xd0b×2 / 0x41:0xd44×2",
		"runtime.glesRenderer": "Mali-G78 MP20", "environment.overlayDeviceCodename": "oriole",
		"cpu.cpuCapacity": "160/498/1024", "memory.cmaTotal": "652 MiB",
		"memory.totalRam": "7.44 GiB", "memory.physicalRam": "7.43 GiB", "memory.kernelMemTotal": "7.44 GiB",
	}
	statuses := map[string]string{}
	for key := range values {
		statuses[key] = "AVAILABLE"
	}
	return values, statuses
}

func TestScoreKernelProjectionIsDecisive(t *testing.T) {
	// 值全部对得上，唯一不对的是文件身份——这正是这套投影的形状：
	// 红方把内容编得和登记画像一模一样，所以内容比对全绿，只有身份露出。
	values, statuses := honestPixel6()
	values[kernelProvenanceParameter] = strings.Join([]string{
		kernelProvenanceSample("/proc/cpuinfo", 1, 111, 2048, 4, 1, 111, 13),
		honestCapacity("0"), honestCapacity("4"),
		kernelProvenanceSample("/proc/meminfo", 1, 222, 4096, 8, 1, 222, 13),
	}, ";")
	// 不要再往 statuses 里塞同一个键：scoreFixture 会因此多造一条没有 value 的同名参数，
	// 覆盖掉真正那条，于是「解析失败」会伪装成「根本没带」——测试就测不到想测的东西。
	score := scoreDevice(values, statuses)

	declaration := scoreAxisByCode(t, score, "declaration")
	if len(scoreDeductionsByCode(declaration, "HARDWARE_CHANNEL_CONFLICT")) == 0 {
		t.Fatalf("投影应当计一次硬件通道冲突：%+v", declaration.Deductions)
	}
	// 被投影的 /proc/cpuinfo 不能再撑起「核集与声明一致」这条结论——
	// 那正是全套投影唯一想保住的东西。
	if len(scoreDeductionsByCode(declaration, "FOREIGN_PROFILE")) != 0 {
		t.Fatalf("投影样本走了 foreign_profile 分支：%+v", declaration.Deductions)
	}
	found := false
	for _, cap := range score.Caps {
		if cap.Code == "DECISIVE_KERNEL_PROJECTION" {
			found = true
			if cap.Band != bandD {
				t.Fatalf("投影的压档 = %v，应为 D", cap.Band)
			}
			if !strings.Contains(cap.Reason, "内核") {
				t.Fatalf("压档理由没说是内核的问题：%q", cap.Reason)
			}
		}
	}
	if !found {
		t.Fatalf("缺 DECISIVE_KERNEL_PROJECTION 上限：%+v", score.Caps)
	}
}

// 看板口径：被投影的读数不许给 S 加分。
//
// 这一条是整件事的终点。前面所有判定（解析、降级、冲突通道）如果没接到这张表上，
// 结果就是「报告上写着 D，而看板上的 S 还是 1」——分越高、证据越假，是这张表最不该有的样子。
func TestSurvivabilityKernelProvenanceChannel(t *testing.T) {
	channelOf := func(report surviveReport, key string) (surviveChannel, bool) {
		for _, channel := range report.Channels {
			if channel.Key == key {
				return channel, true
			}
		}
		return surviveChannel{}, false
	}

	// 1) 诚实：身份核对通过，同期其它通道照旧。
	honest := surviveFixture(map[string]string{
		"system.socModel":         "gs101",
		"cpu.cpuParts":            surviveTensorParts,
		"memory.cmaTotal":         "652 MiB",
		"cpu.cpuCapacity":         "160/498/1024",
		kernelProvenanceParameter: honestProvenance(),
	})
	honestReport := surviveOf(honest, "Pixel 6")
	if channel, ok := channelOf(honestReport, "kernel.provenance"); !ok || channel.State != surviveAgree {
		t.Fatalf("诚实采集的内核身份应判 agree：%+v", honestReport.Channels)
	}
	if channel, ok := channelOf(honestReport, "hardware.coreSet"); !ok || channel.State != surviveNoReference {
		t.Fatalf("诚实采集没带链：核集应被 G2 降成 no-reference（Absent + 同族）：%+v", honestReport.Channels)
	}

	// 2) 被投影（身份类）：核集读数根本不成立，不许记 agree；身份通道是冲突。
	projected := surviveFixture(map[string]string{
		"system.socModel":         "gs101",
		"cpu.cpuParts":            surviveTensorParts,
		"memory.cmaTotal":         "652 MiB",
		"cpu.cpuCapacity":         "160/498/1024",
		kernelProvenanceParameter: adversarialProjectedProvenance,
	})
	projectedReport := surviveOf(projected, "Pixel 6")
	coreSet, ok := channelOf(projectedReport, "hardware.coreSet")
	if !ok {
		t.Fatal("缺 hardware.coreSet 通道")
	}
	if coreSet.State == surviveAgree {
		t.Fatalf("被投影的核集读数被记成 agree：%+v", coreSet)
	}
	if channel, ok := channelOf(projectedReport, "kernel.provenance"); !ok || channel.State != surviveConflict {
		t.Fatalf("投影必须让身份通道判冲突：%+v", projectedReport.Channels)
	}
	if projectedReport.Conflicts == 0 || projectedReport.Status != surviveVerdictDisguised {
		t.Fatalf("投影必须让这台机器判 disguised：status=%s conflicts=%d",
			projectedReport.Status, projectedReport.Conflicts)
	}

	// 2b) open 侧缓存类（NE2213 真实形状）：fd 是缓存小文件、stat 侧真伪文件，
	// 读数没被换过——看板记 agree，不许记冲突（2026-12-15 语料校准）。
	cache := surviveOf(surviveFixture(map[string]string{
		"system.socModel":         "gs101",
		"cpu.cpuParts":            surviveTensorParts,
		"memory.cmaTotal":         "652 MiB",
		"cpu.cpuCapacity":         "160/498/1024",
		kernelProvenanceParameter: realProjectedProvenance,
	}), "Pixel 6")
	if channel, ok := channelOf(cache, "kernel.provenance"); !ok || channel.State != surviveAgree {
		t.Fatalf("缓存类不该判冲突：%+v", cache.Channels)
	}

	// 3) 旧报告：没有这一项，记 missing（不是 agree，也不是 conflict），其它通道照旧参与。
	legacy := surviveFixture(map[string]string{
		"system.socModel": "gs101",
		"cpu.cpuParts":    surviveTensorParts,
	})
	legacyReport := surviveOf(legacy, "Pixel 6")
	channel, ok := channelOf(legacyReport, "kernel.provenance")
	if !ok || channel.State != surviveMissing {
		t.Fatalf("旧报告应记 missing：%+v", channel)
	}
	// 旧报告不带链：核集被 G2 降成 no-reference（Absent + 同族），但带偏它的是
	// 「没有链」，不是 missing 的身份通道——降级原因必须点名链，detail 里不许出现
	// 「字段集 32」那句身份通道的文案。
	if coreSet, ok := channelOf(legacyReport, "hardware.coreSet"); !ok || coreSet.State != surviveNoReference {
		t.Fatalf("旧报告的核集应被 G2 降成 no-reference：%+v", coreSet)
	} else if !strings.Contains(coreSet.Detail, "可信度降级") || strings.Contains(coreSet.Detail, "字段集 32") {
		t.Fatalf("带偏核集的像是身份通道而不是链：%+v", coreSet)
	}
}

func TestScoreHonestProvenanceAddsNoCap(t *testing.T) {
	values, statuses := honestPixel6()
	values[kernelProvenanceParameter] = honestProvenance()
	score := scoreDevice(values, statuses)
	for _, cap := range score.Caps {
		if cap.Code == "DECISIVE_KERNEL_PROJECTION" {
			t.Fatalf("诚实采集被压档了：%+v", cap)
		}
	}
	// 与完全不带这一项时同分同档：加一条通过的检测不该改变任何结论。
	plainValues, plainStatuses := honestPixel6()
	plain := scoreDevice(plainValues, plainStatuses)
	if plain.Value != nil && score.Value != nil && *plain.Value != *score.Value {
		t.Fatalf("诚实采集的分变了：%d → %d", *plain.Value, *score.Value)
	}
	if plain.Band != score.Band {
		t.Fatalf("诚实采集的档变了：%s → %s", plain.Band, score.Band)
	}
}
