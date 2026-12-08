package main

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"testing"
)

// =============================================================================
// 测试退化守卫：把「测试必须保持区分力」变成可执行断言
// =============================================================================
//
// ## 这一组守的是哪一种错
//
// 变异测试（`backend/scripts/mutation_check.py`）发现：`display_geometry` 那条判据的保护，
// 全部来自「三个诚实样本本身有 2%~6% 的偏差」这个事实。真机的 `densityDpi` 是密度桶、
// `sizeEstimate` 来自物理 `xdpi`，两者本来就不是同一个数，所以 1080×2400@420 与声明的
// 6.4 英寸天生差 2%。
//
// 如果有人把这批样本换成一概精确匹配的合成值（分辨率与对角线完全自洽），那么
// `displayGeometryTolerance` 从 25% 改成 1% **也不会有任何测试变红**：
// 守卫还在、还是绿的，但它已经保护不了任何东西。这就是「检验错误」的典型形态——
// 测试名一样、断言一样、绿得一样，只是不再有区分力，而测试名字不会告诉你。
//
// ## 这一组怎么挡
//
// 不复述「判据会响 / 会沉默」（已有测试做了），而是断言**诚实样本与容差之间那段量级真的存在**：
//
//  1. 诚实样本的偏差必须落在 [1%, 7%]（而不是 ≈0）——样本被换成精确值立刻红；
//  2. 容差必须至少是最大诚实偏差的 N 倍，又不能大到形同取消——容差被砍或放大立刻红；
//  3. 被判定的「不诚实样本」必须离边界很远（≥100%）——否则判据只是恰好过关的巧合。
//
// 数字是从**现有反向守卫测试的源码里读出来的**（复用 `readTestSources`），不是抄一份常量。
// 抄常量只能钉住本文件；读源码才能钉住「样本被换掉的那一刻」。
//
// ## 换样本时必须做的事
//
// 换样本 → 必须重算本文件里的 pinned 表（`degradationPinned*`）。
// **数值变了说明区分力变了**；那时要问的不是「测试怎么改绿」，而是
// 「新样本还能不能区分诚实与不诚实」。
//
// ## 本轮没覆盖的同类风险（写在代码里，免得下一个人以为这里已经查完了）
//
//   - `wifi_band`：合法样本 2437/2462 MHz 贴着实 2401–2495 的上沿，
//     越界样本 900 MHz 距边界 1501 MHz。若把越界样本换成 2400（只差 1 MHz），
//     边界 2401 与 2495 就再也没有东西钉住——本条未覆盖。
//   - 一切「拿真实语料当固定输入」的 golden 断言（`score_golden_test.go` 一类）：
//     语料被换成合成一致值后，`-update` 之外的断言也可能集体空转——本条未覆盖。
//   - 判据沉默形态里的「时间 / 顺序」类判据（如 `capturedAt` 窗口）：量级依赖真实
//     报告的时间戳间隔，本轮未逐条清点。

// -----------------------------------------------------------------------------
// 被钉住的实测数值
// -----------------------------------------------------------------------------

// degradationPinnedDisplayDeviations 是 2026-12 从诚实样本算出的偏差，按分辨率索引。
// 换样本必须重算这里。
var degradationPinnedDisplayDeviations = map[string]float64{
	"1080 × 2400": 0.0209, // 420 dpi / 6.4 英寸 → 算出 6.2662 英寸，偏差 2.09%
	"1440 × 3216": 0.0609, // 560 dpi / 6.7 英寸 → 算出 6.2923 英寸，偏差 6.09%
	"1080 × 2340": 0.0398, // 440 dpi / 6.1 英寸 → 算出 5.8573 英寸，偏差 3.98%
}

// degradationPinnedWindowOverflow 是「窗口比屏幕高 60px」那档的面积超出比（导航栏算进窗口高度）：
// 1080×2400 窗口对 1080×2340 屏幕 → +2.56%。5% 的容差就是为它定的，2% 会把真实报告判成缺陷。
const degradationPinnedWindowOverflow = 0.0256

// degradationPinnedSensorGaps 是两份真实报告的 FIFO 真子集差额（count - fifoCount）。
var degradationPinnedSensorGaps = map[[2]int]bool{
	{35, 29}: true,
	{37, 31}: true,
}

// -----------------------------------------------------------------------------
// 读源码的小工具
// -----------------------------------------------------------------------------

// degradationStringLiterals 按出现顺序抠出 Go 源码里的字符串字面量。
//
// 只服务于本文件的「读样本」：被读的样本都是 `{"1080 × 2400", "420 dpi", "6.4 英寸"}`
// 这种纯文本，没有转义，所以不做 Unquote。
func degradationStringLiterals(body string) []string {
	matches := regexp.MustCompile(`"([^"\n]*)"`).FindAllStringSubmatch(body, -1)
	out := make([]string, 0, len(matches))
	for _, match := range matches {
		out = append(out, match[1])
	}
	return out
}

// degradationGuardBody 取某条测试的源码函数体。
//
// 找不到就 Fatal：那条测试是这条量级的唯一来源，它一旦消失，本文件的断言读不到样本、
// 也就无从谈起「守住了谁」——沉默的空转比红更危险。
func degradationGuardBody(t *testing.T, testName string) string {
	t.Helper()
	body, ok := readTestSources(t)[testName]
	if !ok {
		t.Fatalf("找不到测试 %q：它是这条量级的唯一来源，它没了这条守卫就空转了", testName)
	}
	return body
}

// -----------------------------------------------------------------------------
// display_geometry：三个诚实样本的偏差必须真的在 [1%, 7%]
// -----------------------------------------------------------------------------

// degradationHonestDisplaySample 是一组诚实样本（分辨率 / 密度 / 声明的对角线英寸）。
type degradationHonestDisplaySample struct {
	resolution string
	dpi        string
	inches     string
	deviation  float64
}

// degradationDisplayDeviation 用**判据的同一套算法**算偏差（见 display_geometry.go 的
// `diagonalPx / dpi` 与 `|computed-inches| / inches`）。
//
// 刻意复用生产解析器（parseDisplayResolution / parseDisplayDpi / parseDisplayInches）：
// 自己重写一套解析就是「测试自己算了一套数」，解析口径一漂移，量级跟着漂，
// 守卫会以为自己还在守。
func degradationDisplayDeviation(resolution, dpi, inches string) (float64, bool) {
	width, height, ok := parseDisplayResolution(resolution)
	if !ok {
		return 0, false
	}
	dpiValue, ok := parseDisplayDpi(dpi)
	if !ok {
		return 0, false
	}
	inchesValue, ok := parseDisplayInches(inches)
	if !ok || inchesValue <= 0 {
		return 0, false
	}
	computed := math.Hypot(width, height) / dpiValue
	if computed <= 0 {
		return 0, false
	}
	return math.Abs(computed-inchesValue) / inchesValue, true
}

// degradationLooksLikeDisplayPart 判断一个字面量是不是「分辨率/密度/英寸」中的一种。
func degradationLooksLikeDisplayPart(literal string) bool {
	if _, _, ok := parseDisplayResolution(literal); ok {
		return true
	}
	if _, ok := parseDisplayDpi(literal); ok {
		return true
	}
	_, ok := parseDisplayInches(literal)
	return ok
}

// degradationDisplaySamplesFromSource 从反向守卫的源码里按出现顺序取出三元组。
//
// 先滤掉不是几何量的字面量（`"display.resolution"` 这种 map 键会夹在值中间：
// 一处写 `{"1080 × 2400", "420 dpi", ...}`，另一处写 `"display.densityDpi": "160 dpi"`，
// 直接按位置配对会在第二种写法上读出 0 组、把守卫变成空转），再按「三个连续」取：
// 分辨率、密度、英寸——顺序即语义，不做猜测。
//
// 三元组被换成 `1080 × 2400` / `420 dpi` / `6.27 英寸` 这种精确自洽值，偏差照样算得出来、
// 只是变成 ≈0；这正是下面那条下界要抓的形态。
func degradationDisplaySamplesFromSource(body string) []degradationHonestDisplaySample {
	literals := make([]string, 0, 8)
	for _, literal := range degradationStringLiterals(body) {
		if degradationLooksLikeDisplayPart(literal) {
			literals = append(literals, literal)
		}
	}
	out := make([]degradationHonestDisplaySample, 0, 4)
	for i := 0; i+2 < len(literals); {
		deviation, ok := degradationDisplayDeviation(literals[i], literals[i+1], literals[i+2])
		if !ok {
			i++
			continue
		}
		out = append(out, degradationHonestDisplaySample{
			resolution: literals[i], dpi: literals[i+1], inches: literals[i+2], deviation: deviation,
		})
		i += 3
	}
	return out
}

// TestDegradationDisplayGeometryHonestSamplesCarryRealDeviation 钉住「诚实样本有 1%~7% 偏差」。
//
// 保护的退化：样本被换成「分辨率与对角线完全自洽」的合成值。
// 退化后谁看不见：`TestDisplayGeometrySilentOnRealCombinations` 还是绿的、
// 本仓库的变异测试里 `displayGeometryTolerance 0.25 → 0.01` 那条也还是绿的——
// 也就是说，「容差为什么必须是 25% 而不是 1%」这个知识**彻底消失**，而没人会看到红。
func TestDegradationDisplayGeometryHonestSamplesCarryRealDeviation(t *testing.T) {
	const (
		// 下界 1%：诚实样本一旦被换成精确匹配，偏差掉到 0 附近，这条立刻红。
		deviationFloor = 0.01
		// 上界 7%：按实测定的。1440×3216@560 → 6.7 英寸的偏差是 6.09%，
		// 需求里写的「6%」上界会把它自己判红；留约 1pp 余量给「样本换成另一台真机」。
		deviationCeiling = 0.07
	)
	// 最大诚实偏差的下界：容差必须真的被这段偏差顶上去。取 5.5%——低于实测 6.09%，
	// 又高于「随便一份样本」的 2%，确保守的是最大的那一份，而不是 trio 里顺手的那份。
	const maxDeviationFloor = 0.055
	// 容差至少是最大诚实偏差的 3 倍（实测 25% / 6.09% ≈ 4.1 倍）。
	// 这个倍数就是「容差为什么是 25% 而不是 1%」的数学表达。
	const toleranceFactor = 3.0
	// 容差也不能被反过来放大到形同取消：放大到 50% 以上，
	// 一台 6 英寸屏配 4 英寸声明都不会响，判据成了纯装饰。
	const toleranceCeiling = 0.5

	samples := degradationDisplaySamplesFromSource(
		degradationGuardBody(t, "TestDisplayGeometrySilentOnRealCombinations"))
	if len(samples) != 3 {
		t.Fatalf("诚实样本应有 3 组，源码里读出 %d 组：样本表被删或换格式了，这条守卫已读不到要守的东西", len(samples))
	}

	maxDeviation := 0.0
	for _, sample := range samples {
		t.Logf("诚实样本 %s @ %s → 声明 %s：偏差 %.2f%%",
			sample.resolution, sample.dpi, sample.inches, sample.deviation*100)

		// 下界：这是「样本被换成精确值」的唯一探测器。退化后——
		// 变异测试、CI、肉眼——全都看不见，因为 1% 容差在精确样本上依然沉默。
		if sample.deviation < deviationFloor {
			t.Errorf("样本 %s @ %s → %s 的偏差只有 %.2f%%，低于 %.0f%%：样本可能已被换成精确自洽的合成值，"+
				"这段偏差是「容差 25%%」存在的唯一理由，它没了判据就退化成空转",
				sample.resolution, sample.dpi, sample.inches, sample.deviation*100, deviationFloor*100)
		}
		// 上界：偏差太大就不是「正常误差」而是判据判错了——反向守卫自己也该红。
		if sample.deviation > deviationCeiling {
			t.Errorf("样本 %s @ %s → %s 的偏差 %.2f%% 超出 %.0f%%：它已经不是「诚实样本」，反向守卫保护不了任何真实组合",
				sample.resolution, sample.dpi, sample.inches, sample.deviation*100, deviationCeiling*100)
		}
		// 逐份钉死实测值。换样本必须重算这条；数值变了说明区分力变了。
		expected, pinned := degradationPinnedDisplayDeviations[sample.resolution]
		if !pinned {
			t.Errorf("出现了没被钉住的样本 %q：换样本就必须重算 degradationPinnedDisplayDeviations，"+
				"否则「差异量级」这回事又变成没人检查的口头约定", sample.resolution)
		} else if diff := math.Abs(sample.deviation - expected); diff > 0.005 {
			t.Errorf("样本 %s 的偏差实测 %.2f%%，钉住的是 %.2f%%，差 %.2fpp：样本数值变了。"+
				"换样本必须重算这条；数值变了说明区分力变了",
				sample.resolution, sample.deviation*100, expected*100, diff*100)
		}
		if sample.deviation > maxDeviation {
			maxDeviation = sample.deviation
		}
	}

	// 三份钉住的样本必须一份不少。少一份就少一条量级；只剩 2%（1080×2400）那一份时，
	// 「容忍 25%」看起来仍然是必要的，但 5 GHz 那类真机（6% 档）就被悄悄放进了未覆盖区。
	for resolution := range degradationPinnedDisplayDeviations {
		found := false
		for _, sample := range samples {
			if sample.resolution == resolution {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("钉住的诚实样本 %q 从源码里消失了：样本表缩水意味着覆盖量级减少，"+
				"而剩下的样本照样能让反向守卫绿着", resolution)
		}
	}

	if maxDeviation < maxDeviationFloor {
		t.Errorf("最大诚实偏差只有 %.2f%%，低于 %.1f%%：容差不再被真实误差顶住，可以被安全地砍到 3%%——"+
			"换句话说，判据的保护已经归零，而测试不会告诉你",
			maxDeviation*100, maxDeviationFloor*100)
	}
	if displayGeometryTolerance < toleranceFactor*maxDeviation {
		t.Errorf("容差 %.2f%% 不到最大诚实偏差 %.2f%% 的 %.0f 倍：诚实真机会被误报，"+
			"反向守卫 TestDisplayGeometrySilentOnRealCombinations 的前提已经不成立",
			displayGeometryTolerance*100, maxDeviation*100, toleranceFactor)
	}
	if displayGeometryTolerance > toleranceCeiling {
		t.Errorf("容差被放大到 %.2f%%（上限 %.2f%%）：6 英寸屏配 4 英寸声明也不会响，判据成了装饰",
			displayGeometryTolerance*100, toleranceCeiling*100)
	}

	// 交叉核对：本文件算的偏差与生产判据必须得出同一个结论。
	// 一旦有人改了生产算法而没改这里，这条会红——它防的是「守卫量级与实际判据脱钩」。
	for _, sample := range samples {
		values := map[string]string{
			"display.resolution":   sample.resolution,
			"display.densityDpi":   sample.dpi,
			"display.sizeEstimate": sample.inches,
		}
		gap := displayGeometryFinding(scoreFixture(values, nil))
		if sample.deviation <= displayGeometryTolerance && gap != nil {
			t.Errorf("本文件算出偏差 %.2f%%（在容差内），判据却报了缺口：两边算法已经脱钩", sample.deviation*100)
		}
		if sample.deviation > displayGeometryTolerance && gap == nil {
			t.Errorf("本文件算出偏差 %.2f%%（超容差），判据却沉默：两边算法已经脱钩", sample.deviation*100)
		}
	}
}

// TestDegradationDisplayGeometryFlaggedRewriteHasHugeMargin 钉住「不诚实样本离边界足够远」。
//
// 保护的退化：把「420→160」这种暴涨样本换成「420→425」这类只差 1% 的擦边样本。
// 退化后谁看不见：`TestDisplayGeometryFlagsRewrittenDensity` 依然绿（它只要求「响了」），
// 但判据从此只在精确边界上有效——真实性判断退化成数值巧合，容差再随便挪一点就失守。
func TestDegradationDisplayGeometryFlaggedRewriteHasHugeMargin(t *testing.T) {
	const (
		// 不诚实样本的偏差下界取 100%：420→160 实测 157%。
		// 只有远大于容差，「响了」才说明判据有区分力而不是随手撞上。
		flagMarginFloor = 1.0
		// 相对容差的倍数：必须 ≥ 4 倍，否则「容差改小一点」就能让这条判据既误报又不误报得刚刚好。
		flagToleranceFactor = 4.0
	)

	// 样本本身也从源码里读：钉死一个写在这里的副本，生产测试的样本被换掉时
	// 这条守卫照样绿——那正是「守卫看起来还在、实际只在守自己抄的那份」。
	samples := degradationDisplaySamplesFromSource(
		degradationGuardBody(t, "TestDisplayGeometryFlagsRewrittenDensity"))
	if len(samples) != 1 {
		t.Fatalf("不诚实样本应恰好 1 组，源码里读出 %d 组：「会响」那条分支的输入被换掉了", len(samples))
	}
	sample := samples[0]
	deviation := sample.deviation

	values := map[string]string{
		"display.resolution":   sample.resolution,
		"display.densityDpi":   sample.dpi, // 真实值 420：把界面改成另一台机器的观感
		"display.sizeEstimate": sample.inches,
	}
	t.Logf("改写样本 %s @ %s → 声明 %s：偏差 %.1f%%（容差 %.0f%%）",
		sample.resolution, sample.dpi, sample.inches, deviation*100, displayGeometryTolerance*100)

	if deviation < flagMarginFloor {
		t.Errorf("改写样本偏差只有 %.1f%%，低于 %.0f%%：它离容差太近，"+
			"「判据响了」这句话不再证明判据有区分力", deviation*100, flagMarginFloor*100)
	}
	if deviation < flagToleranceFactor*displayGeometryTolerance {
		t.Errorf("改写样本偏差 %.1f%% 不到容差 %.0f%% 的 %.0f 倍：容差稍微一动，这条就从「必响」变成「看运气」，"+
			"而 TestDisplayGeometryFlagsRewrittenDensity 不会因此变红",
			deviation*100, displayGeometryTolerance*100, flagToleranceFactor)
	}

	gap := displayGeometryFinding(scoreFixture(values, nil))
	if gap == nil || gap.Reason != scoreReasonDisplayGeometryInconsistent {
		t.Fatalf("改写样本没有报缺口：%+v", gap)
	}
}

// -----------------------------------------------------------------------------
// window_bounds：窗口面积超出屏幕 2.56% 那一档必须还在
// -----------------------------------------------------------------------------

// degradationWindowSample 是一组（窗口, 屏幕）样本与它的面积超出比。
type degradationWindowSample struct {
	window   string
	display  string
	overflow float64
}

// degradationWindowVerdict 用判据自己回答「面积超出 overflow 的窗口，判据沉默吗」。
//
// 为什么不抄常量、也不读源码字面量：
//
//   - 那个 `displayArea*1.05` 没有常量名，抄一份 0.05 到测试里会脱钩：生产改成 1.02，
//     抄的那份还是 0.05，这条守卫照样绿——正好是它要防的那种「绿着但不管事」；
//   - 读源码字面量能挡住脱钩，却会被格式改动绊倒，而且验的是「源码里写着 1.05」，
//     不是「容差真的在 5% 这一档」。
//
// 直接问判据最稳：给它面积比恰好的组合，看它响不响。窗口高取整，面积比是精确的。
func degradationWindowVerdict(t *testing.T, overflow float64) *scoreUndetermined {
	t.Helper()
	const (
		displayWidth  = 1080
		displayHeight = 2400
	)
	windowHeight := int(math.Round(float64(displayHeight) * (1 + overflow)))
	values := map[string]string{
		"display.windowSize": fmt.Sprintf("%d × %d px", displayWidth, windowHeight),
		"display.resolution": fmt.Sprintf("%d × %d", displayWidth, displayHeight),
	}
	return windowFitsDisplayFinding(scoreFixture(values, nil))
}

// degradationWindowSamplesFromSource 从源码里按出现顺序取出（窗口, 屏幕）对。
//
// 同 display 那一侧：先滤掉不是像素对的字面量（`"display.windowSize"` 这类 map 键
// 会夹在两个值中间，按位置配对会读出 0 组、让「会响」那条守卫空转），再两两配对。
func degradationWindowSamplesFromSource(body string) []degradationWindowSample {
	pixels := make([]string, 0, 8)
	for _, literal := range degradationStringLiterals(body) {
		if _, _, ok := parsePixelPair(literal); ok {
			pixels = append(pixels, literal)
		}
	}
	out := make([]degradationWindowSample, 0, 4)
	for i := 0; i+1 < len(pixels); i += 2 {
		windowWidth, windowHeight, okWindow := parsePixelPair(pixels[i])
		width, height, okDisplay := parsePixelPair(pixels[i+1])
		if !okWindow || !okDisplay || width*height <= 0 {
			continue
		}
		out = append(out, degradationWindowSample{
			window:   pixels[i],
			display:  pixels[i+1],
			overflow: windowWidth*windowHeight/(width*height) - 1,
		})
	}
	return out
}

// TestDegradationWindowBoundsHonestOverflowCarriesRealMagnitude 钉住「窗口+2.56%」这一档。
//
// 保护的退化：把「1080×2400 窗口 / 1080×2340 屏幕」换成两边精确相等。
// 退化后谁看不见：`TestWindowFitsDisplaySilentOnRealValues` 全绿，
// 而 5% 容差就可以被砍到 0.1%（甚至 0）——没有测试会红。
// 更隐蔽的一层：源码注释里「第一版就是 2%，测试立刻红」这段经验，
// 在样本精确相等之后变成不可复现的传说，下一个人只会看到一条随便取值的容差。
func TestDegradationWindowBoundsHonestOverflowCarriesRealMagnitude(t *testing.T) {
	const (
		// 下界 2%：2% 正是这条判据第一版的容差，它会把「导航栏算进窗口高度」的真实报告判成缺陷。
		// 样本一旦被换成精确相等，超出比掉到 0，这条立刻红。
		overflowFloor = 0.02
		// 容差的行为下界：面积超出 4% 必须仍然沉默（实测 5%）。
		// 4% 这个数就是「容差不能是 2%、也不能贴着 2.56% 走」的量化表达。
		toleranceLowerProbe = 0.04
		// 容差的行为上界：面积超出 11% 必须已经报缺口。
		// 越过这条，「窗口比屏幕大两成」也不再响，判据名存实亡。
		toleranceUpperProbe = 0.11
		// 探测出的容差下界至少是最大真实超出比的 1.5 倍（4% / 2.56% ≈ 1.56 倍）。
		toleranceFactor = 1.5
	)

	samples := degradationWindowSamplesFromSource(
		degradationGuardBody(t, "TestWindowFitsDisplaySilentOnRealValues"))
	if len(samples) < 3 {
		t.Fatalf("诚实样本应 ≥3 组，源码里读出 %d 组：样本表被删或换格式了，这条守卫已读不到要守的东西", len(samples))
	}

	maxOverflow := math.Inf(-1)
	for _, sample := range samples {
		t.Logf("诚实样本 窗口 %s / 屏幕 %s：面积超出 %.2f%%", sample.window, sample.display, sample.overflow*100)
		if sample.overflow > maxOverflow {
			maxOverflow = sample.overflow
		}
	}

	if maxOverflow < overflowFloor {
		t.Errorf("最大诚实超出比只有 %.2f%%，低于 %.0f%%：样本已被换成精确相等（或窗口都比屏幕小），"+
			"容差从此可以被安全地砍到 0.1%%——判据保护「窗口不可能比屏幕大」的能力已经归零，没人会看见",
			maxOverflow*100, overflowFloor*100)
	}
	if diff := math.Abs(maxOverflow - degradationPinnedWindowOverflow); diff > 0.002 {
		t.Errorf("实测最大超出比 %.2f%%，钉住的是 %.2f%%，差 %.2fpp：样本数值变了。"+
			"换样本必须重算这条；数值变了说明区分力变了", maxOverflow*100, degradationPinnedWindowOverflow*100, diff*100)
	}

	// 容差量级：用判据自己探两个点，把它夹在 [4%, 11%) 之间。
	// 这一对断言合起来表达的就是「容差为什么必须是 5% 这一档」——
	// 砍到 2% 会被 4% 那个探测点抓出来（真实报告的 2.56% 立刻误报），
	// 放大到 11% 以上会被另一个探测点抓出来（窗口大两成也不响）。
	if gap := degradationWindowVerdict(t, toleranceLowerProbe); gap != nil {
		t.Errorf("面积超出 %.0f%% 时判据已经报缺口：容差被砍到了 %.0f%% 以下，"+
			"真实报告「窗口高 60px（导航栏）」的 %.2f%% 必然误报——"+
			"而 TestWindowFitsDisplaySilentOnRealValues 此刻可能还绿着（若样本已被换成精确相等）",
			toleranceLowerProbe*100, toleranceLowerProbe*100, maxOverflow*100)
	}
	if gap := degradationWindowVerdict(t, toleranceUpperProbe); gap == nil {
		t.Errorf("面积超出 %.0f%% 时判据仍沉默：容差被放大到 %.0f%% 以上，"+
			"「窗口不可能比屏幕大」这条判据已经名存实亡", toleranceUpperProbe*100, toleranceUpperProbe*100)
	}
	if toleranceLowerProbe < toleranceFactor*maxOverflow {
		t.Errorf("探测出的容差下界 %.0f%% 不到最大真实超出比 %.2f%% 的 %.1f 倍："+
			"真实数据贴着容差走，「5%% 而不是 2%%」的理由就消失了",
			toleranceLowerProbe*100, maxOverflow*100, toleranceFactor)
	}

	// 交叉核对：生产判据对全部诚实样本必须沉默。
	for _, sample := range samples {
		values := map[string]string{
			"display.windowSize": sample.window,
			"display.resolution": sample.display,
		}
		if gap := windowFitsDisplayFinding(scoreFixture(values, nil)); gap != nil {
			t.Errorf("%s / %s 是诚实样本，判据却报了缺口：%+v（本文件与生产判据口径脱钩）", sample.window, sample.display, gap)
		}
	}
}

// TestDegradationWindowBoundsDoubledWindowHasHugeMargin 钉住「不诚实样本离边界足够远」。
//
// 保护的退化：把「窗口翻倍（4 倍面积）」换成「1080×2450 对 1080×2400」这种擦边样本。
// 退化后谁看不见：`TestWindowLargerThanDisplayFiresOnOverflow` 依然绿，
// 但「5% 容差挡住的是翻倍式改写」这条经验随之作废——真实报告里的 2.56% 与擦边的 1% 分不开了。
func TestDegradationWindowBoundsDoubledWindowHasHugeMargin(t *testing.T) {
	const (
		flagMarginFloor     = 1.0 // 不诚实样本至少超出 100%（翻倍实测 +300%）
		flagToleranceFactor = 4.0
	)

	// 容差的行为下界（与上面那条测试用同一个探测点）：4%。
	// 拿它当「已知容差不会低于 4%」的下界来算倍数——不抄生产常量，也不读源码字面量。
	const toleranceLowerProbe = 0.04

	samples := degradationWindowSamplesFromSource(
		degradationGuardBody(t, "TestWindowLargerThanDisplayFiresOnOverflow"))
	if len(samples) < 1 {
		t.Fatalf("不诚实样本一个都没读出来：这条判据的「会响」分支已经没有输入，守卫空转")
	}

	for _, sample := range samples {
		t.Logf("不诚实样本 窗口 %s / 屏幕 %s：面积超出 %.0f%%", sample.window, sample.display, sample.overflow*100)
		if sample.overflow < flagMarginFloor {
			t.Errorf("不诚实样本超出只有 %.0f%%，低于 %.0f%%：它离 %.0f%% 容差太近，"+
				"「判据响了」不再说明它有区分力", sample.overflow*100, flagMarginFloor*100, toleranceLowerProbe*100)
		}
		if sample.overflow < flagToleranceFactor*toleranceLowerProbe {
			t.Errorf("不诚实样本超出 %.0f%% 不到容差下界 %.0f%% 的 %.0f 倍：容差稍微一动，这条就从「必响」变成「看运气」，"+
				"而 TestWindowLargerThanDisplayFiresOnOverflow 不会因此变红",
				sample.overflow*100, toleranceLowerProbe*100, flagToleranceFactor)
		}
	}
}

// -----------------------------------------------------------------------------
// sensor_count：真实报告的 FIFO 差额是 6（29/35、31/37），不是 0
// -----------------------------------------------------------------------------

// degradationSensorSample 是一组（总数, FIFO 数）样本。
type degradationSensorSample struct {
	count int
	fifo  int
}

// degradationSensorSamplesFromSource 从源码里按出现顺序取出整数对。
//
// 过滤掉 map 键（`"sensors.count"` 读不成整数）后再两两配对。
func degradationSensorSamplesFromSource(body string) []degradationSensorSample {
	numbers := make([]int, 0, 8)
	for _, literal := range degradationStringLiterals(body) {
		if value, ok := parseSensorCount(literal); ok {
			numbers = append(numbers, value)
		}
	}
	out := make([]degradationSensorSample, 0, 4)
	for i := 0; i+1 < len(numbers); i += 2 {
		out = append(out, degradationSensorSample{count: numbers[i], fifo: numbers[i+1]})
	}
	return out
}

// TestDegradationSensorFifoHonestGapCarriesRealMagnitude 钉住「真实报告是真子集，差额 6」。
//
// 保护的退化：把两份真实报告（29/35、31/37）换成「全有或全无」的合成值
// （35/35 与 35/0）。那样 `fifo <= total` 与 `fifo < total`、甚至 `fifo == total`
// 都分不出来——判据看起来还在守子集关系，实际只是「数字相等」的巧合。
// 退化后谁看不见：`TestSensorFifoCountSilentOnRealValues` 全绿（35/35 与 35/0 照样沉默），
// 变异测试里 `fifo <= total → fifo < total` 那条变红的唯一原因也就只剩 35/35 那一笔，
// 于是「为什么必须容忍相等」这件事没人说得清。
func TestDegradationSensorFifoHonestGapCarriesRealMagnitude(t *testing.T) {
	const (
		// 差额下界 5：实测两份都是 6。
		gapFloor = 5
		// 真子集的比例区间：0.70~0.95。低于 0.70 就是「几乎都没 FIFO」，
		// 高于 0.95 就逼近相等，两种都让「子集」这件事变得难以区分。
		ratioFloor = 0.70
		ratioCeil  = 0.95
	)

	samples := degradationSensorSamplesFromSource(
		degradationGuardBody(t, "TestSensorFifoCountSilentOnRealValues"))

	strict, equal := 0, 0
	for _, sample := range samples {
		t.Logf("诚实样本 count=%d fifoCount=%d（差额 %d）", sample.count, sample.fifo, sample.count-sample.fifo)

		if sample.fifo > sample.count {
			t.Errorf("诚实样本里出现了 FIFO 超总数：count=%d fifo=%d，样本表被写坏了", sample.count, sample.fifo)
			continue
		}
		// 生产判据必须沉默——否则反向守卫的口径已经变了。
		values := map[string]string{
			"sensors.count":     strconv.Itoa(sample.count),
			"sensors.fifoCount": strconv.Itoa(sample.fifo),
		}
		if gap := sensorFifoCountFinding(scoreFixture(values, nil)); gap != nil {
			t.Errorf("count=%d fifo=%d 是诚实样本，判据却报了缺口：%+v", sample.count, sample.fifo, gap)
		}

		if sample.count == sample.fifo {
			// 相等这一档必须留着：它是 `<=` 与 `<` 的唯一分界线。
			// 少了它，变异 `fifo <= total → fifo < total` 就再没有反向守卫。
			equal++
			continue
		}
		if sample.fifo == 0 {
			// 「一个传感器都不支持 FIFO」是平凡情形，不构成区分力，不计入。
			continue
		}
		strict++
		if gap := sample.count - sample.fifo; gap < gapFloor {
			t.Errorf("count=%d fifo=%d 的差额只有 %d，低于 %d：真实报告的真子集被换成了擦边值，"+
				"「fifoCount 是真子集」这条经验从此只靠一个差 1 的样本撑着，判据的区分力跟着掉",
				sample.count, sample.fifo, gap, gapFloor)
		}
		ratio := float64(sample.fifo) / float64(sample.count)
		if ratio < ratioFloor || ratio > ratioCeil {
			t.Errorf("count=%d fifo=%d 的比例 %.3f 落在 [%.2f, %.2f] 之外：它不再是有代表性的真子集，"+
				"「子集关系」与「恰好接近相等」已经分不开", sample.count, sample.fifo, ratio, ratioFloor, ratioCeil)
		}
	}

	if strict < 2 {
		t.Errorf("真正的真子集样本只有 %d 组（应 ≥2）：样本被换成「全有或全无」，判据退化成数字相等检查。"+
			"换样本必须重算这条；数值变了说明区分力变了", strict)
	}
	if equal < 1 {
		t.Errorf("样本表里没有「fifoCount == count」这一档：它是 `<=` 与 `<` 的唯一分界线，" +
			"少了它，变异 fifo<=total→fifo<total 就再也抓不住——而且没人会看见")
	}

	// 逐份钉死实测差额。换样本必须重算这条；数值变了说明区分力变了。
	for pinned := range degradationPinnedSensorGaps {
		found := false
		for _, sample := range samples {
			if sample.count == pinned[0] && sample.fifo == pinned[1] {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("钉住的诚实样本 count=%d fifoCount=%d 从源码里消失了：实测差额 %d 是这条判据唯一的量级来源",
				pinned[0], pinned[1], pinned[0]-pinned[1])
		}
	}
}

// TestDegradationSensorFifoFlaggedExcessHasHugeMargin 钉住「不诚实样本差额足够大」。
//
// 保护的退化：把 10/20（超一倍）换成 10/11 这种擦边值。
// 退化后谁看不见：`TestSensorFifoCountFlagsImpossibleTotal` 依然绿，
// 而 `fifo <= total` 的方向一旦写反（`fifo >= total`），擦边样本可能同样过关——
// 判据的「不可能」性质从子集关系退化成数值巧合。
func TestDegradationSensorFifoFlaggedExcessHasHugeMargin(t *testing.T) {
	const (
		excessFloor = 5   // 超出的绝对数下界
		ratioFloor  = 1.5 // fifoCount / count 的下界（10/20 实测 2.0）
	)

	samples := degradationSensorSamplesFromSource(
		degradationGuardBody(t, "TestSensorFifoCountFlagsImpossibleTotal"))

	found := 0
	for _, sample := range samples {
		if sample.fifo <= sample.count {
			continue
		}
		found++
		excess := sample.fifo - sample.count
		ratio := float64(sample.fifo) / float64(sample.count)
		t.Logf("不诚实样本 count=%d fifoCount=%d：超出 %d（%.2f 倍）", sample.count, sample.fifo, excess, ratio)
		if excess < excessFloor {
			t.Errorf("不诚实样本只超出 %d（%d/%d），低于 %d：它离边界太近，"+
				"「判据响了」不再证明子集关系被违反", excess, sample.fifo, sample.count, excessFloor)
		}
		if ratio < ratioFloor {
			t.Errorf("不诚实样本比例只有 %.2f（%d/%d），低于 %.1f：擦边样本会让判据看起来会响、实际只是恰好过关",
				ratio, sample.fifo, sample.count, ratioFloor)
		}
	}

	if found == 0 {
		t.Fatalf("「会响」分支一个样本都没有：TestSensorFifoCountFlagsImpossibleTotal 的输入被换成了合法值，"+
			"这条判据的响与不响都不再被检查（%d 组样本里没有 fifo>count）", len(samples))
	}
}

// 末尾提醒：本文件对 displayGeometryTolerance 的断言全部按「百分比相对误差」解释。
// 只要 display_geometry.go 把容差改成绝对像素差（单位变了），上面那几条断言就不再表达
// 「诚实真机的偏差是多少」——那时必须重写，而不是把阈值调成绿的。
