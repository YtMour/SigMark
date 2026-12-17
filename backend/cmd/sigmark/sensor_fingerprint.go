package main

// 通道九：传感器器件指纹（sensors.fingerprint，字段集 35）。
//
// ## 这条通道为什么能成立
//
// 评估文档（docs/SENSOR-CAMERA-FINGERPRINT.md）在红方实验台上做了双观察对照：App 侧
// 37 项硬件传感器与 shell **逐项一致**，器件 vendor（STMicro / MEMSIC / AMS / InvenSense）
// 原样保留，而同一份报告声明的是 mt6985 / Xiaomi corot。相机那条同形状的通道已经死了——
// App 侧两路摄像头逐字段命中注入的 ym provider，改机层把整路接管了。传感器没死，
// 因为要抹掉它得伪造整个 SensorService 的器件描述，等于重写 HAL。
//
// ## 判据：登记摘要 + 登记别名，两条独立轴
//
// 第一版草稿写的是「观测 vendor 集合与声明机型零交集即冲突」。真机报告 f650cd7f
// （NE2213 / lemonadep，2026-12-16）把它打回：那台机器的 vendor 集合
// {STMicro, MEMSIC, AMS, InvenSense, Google} 与 oriole 的签名**逐字相同**——
// 这几家是商品化传感器厂商，跨 OEM 共用，vendor 集合根本没有区分度。
// 有区分度的是**整串指纹的摘要**：同一台机器的器件描述（type/vendor/量程/分辨率/
// 功耗/最小延迟）是它的器件级身份，改声明层改不到它。
//
// 所以登记表是两条轴：
//
//   - **digest 轴**：sha256(整串指纹) → 家族。见过这台机器的器件描述，就认得它；
//   - **别名轴**：声明串（device / model / socModel）→ 家族。声明侧落在哪一族。
//
// 四条分支：两轴同族 agree；两轴异族 conflict；digest 有而别名空（或落在别族）
// ——conflict，这正是红方壳的形状：器件描述没动、声明层改了；digest 没登记
// 一律 no-reference，vendor 签名单独**永远不定罪**（商品化厂商不构成证据）。
//
// ## 登记表为什么只有两行
//
// lemonadep 那行来自 2026-12-16 真机报告 f650cd7f（1.43.7 第一份 fs35 报告）；
// oriole 那行只有别名轴（vendor 集合与 lemonadep 相同，digest 轴等第一份真 oriole
// 报告进来再补）。宁可登记表薄，也不拿猜的摘要去判冲突。
import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
)

// sensorFingerprintFamily 是一个登记签名：digest 轴（可能为空）+ 别名轴。
type sensorFingerprintFamily struct {
	id       string
	digest   string   // sha256 hex 的整串指纹；空串表示 digest 轴还没登记
	vendors  []string // 别名轴命中但 digest 轴空时的弱证据（只升 agree，不定罪）
	declared []string // 小写；对 device / model / 声明串做包含匹配
}

// sensorFingerprintDigest 是整串指纹的登记键。整串由采集端排好顺序（type 升序、
// " · " 分隔），所以同一台机器同一份 ROM 的串是稳定的；ROM 升级改了浮点格式
// 也会让摘要变——那是安全方向：变成「没登记」而不是变成「冲突」。
func sensorFingerprintDigest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

var sensorFingerprintFamilies = []sensorFingerprintFamily{
	{
		// NE2213 / lemonadep（OnePlus 10 Pro，sm8475）。digest 轴空着——**命名沉默**：
		// 真 lemonadep 还没进过 fs35。旧值 17cdde33… 在 2026-12-17 被证明是
		// oriole 的串（见 oriole 那行），搬走了；vendor 集合也一起清空——
		// 那组 stmicro/memsic/… 是 Pixel 6 的器件清单，真 OnePlus 10 Pro 的
		// vendor 集合在拿到第一份真机 fs35 报告之前没有书面参照。
		// 沉默方向：digest 未登记 + 别名命中 lemonadep + vendor 命中 0 →
		// no-reference「没有登记」，等真机样本。
		id:      "lemonadep",
		vendors: nil,
		declared: []string{"lemonadep", "ne2213", "sm8475", "oneplus 10 pro"},
	},
	{
		// oriole = Pixel 6 / Tensor gs101。digest 17cdde33… 逐字来自报告 f650cd7f
		// （2026-12-16，无资产绑定）——当年按声明层记成了 lemonadep 家族，
		// 2026-12-17 被报告 5aaaa50e 拆穿：同一串摘要出现在 Pixel 6 实验台
		// （伪装 NE2213）的上传里，串首 STMicro/MEMSIC/Google 是 Pixel 6 的
		// 器件清单。摘要没错，**家族记错了主人**——搬回 oriole 名下。
		// 此后 6bbfb1ed（Pixel 6 伪装资产）的三份报告全部 digest-hit oriole +
		// 声明 lemonadep 族 → conflict，这是这张表第一次在活体语料上定罪。
		id:      "oriole",
		digest:  "17cdde330f7ae1593809aaf88f20f1d5c6cf4645a9ce4f802dc130e81e74eeb1",
		vendors: []string{"stmicro", "memsic", "ams", "invensense", "google"},
		declared: []string{"oriole", "pixel 6", "pixel_6", "gs101", "tensor"},
	},
	{
		// MI 8 / dipper（Snapdragon 845）。digest 来自真机报告 4706f45f
		// （1.43.11 的第一份 fs35 报告，2026-12-17）——39 行器件描述，含六个
		// 小米私有 8 位类型号段（33171005/33171027/…），正是 {1,10} 那次修复
		// 的真机样本。vendor 集合与 lemonadep/oriole 完全不同（qualcomm/akm/
		// ams ag/bosch/xiaomi 对 stmicro/memsic/…），商品化厂商这条轴在小米
		// 器件上反而有区分度——但按纪律它仍只作弱证据，定罪权在 digest 轴。
		id:      "dipper",
		digest:  "c8401ec61cd5370992f8ad2a3775d4469b57a91184418d6fdd287cf1a08969a8",
		vendors: []string{"qualcomm", "akm", "ams ag", "bosch", "xiaomi"},
		declared: []string{"dipper", "mi 8", "sdm845", "xiaomi mi 8"},
	},
}

// sensorFingerprintVendors 把指纹串拆成小写 vendor 多重集与行数。
func sensorFingerprintVendors(value string) (vendors []string, rows int) {
	if value == "" {
		return nil, 0
	}
	for _, row := range strings.Split(value, " · ") {
		parts := strings.Split(row, "|")
		if len(parts) < 2 {
			continue
		}
		vendor := strings.ToLower(strings.TrimSpace(parts[1]))
		if vendor != "" {
			vendors = append(vendors, vendor)
		}
		rows++
	}
	return vendors, rows
}

// matchSensorFingerprintDigest 答「这串指纹登记在哪个家族名下」。
func matchSensorFingerprintDigest(digest string) (sensorFingerprintFamily, bool) {
	for _, family := range sensorFingerprintFamilies {
		if family.digest != "" && family.digest == digest {
			return family, true
		}
	}
	return sensorFingerprintFamily{}, false
}

// declaredSensorFamily 答「声明侧落在哪一族」。读 system.device、system.model 与
// 声明串三处：改机层改的是属性层，三处一起看才不会被单处占位写法骗过去。
func declaredSensorFamily(read surviveReader, decl surviveDecl) string {
	hay := strings.ToLower(strings.TrimSpace(read("system.device")) + " " +
		strings.TrimSpace(read("system.model")) + " " + decl.declaredText)
	if strings.TrimSpace(hay) == "" {
		return ""
	}
	for _, family := range sensorFingerprintFamilies {
		for _, alias := range family.declared {
			if strings.Contains(hay, alias) {
				return family.id
			}
		}
	}
	return ""
}

// vendorHitsFamily 答「观测 vendor 集合是否覆盖某族的弱证据签名」。
func vendorHitsFamily(vendors []string, family sensorFingerprintFamily) bool {
	seen := make(map[string]bool, len(vendors))
	for _, v := range vendors {
		seen[v] = true
	}
	hits := 0
	for _, v := range family.vendors {
		if seen[v] {
			hits++
		}
	}
	return hits >= 2
}

// surviveChannelSensorFingerprint 是通道九。
func surviveChannelSensorFingerprint(read surviveReader, decl surviveDecl) surviveChannel {
	value := read("sensors.fingerprint")
	vendors, rows := sensorFingerprintVendors(value)
	if rows < 8 {
		// 8 行是「采集器真的跑了」的下限：评估文档实测 37 项，AOSP 融合传感器再少
		// 也有 8 项。低于它说明这条字段没带或只带了一半，两种都是未读。
		return surviveChannel{"sensor.fingerprint", "传感器器件指纹", layerDevice, surviveUnread,
			"这次采集没带器件指纹（或只带了 " + strconv.Itoa(rows) + " 行）；设备自述与判定都不用它"}
	}
	digest := sensorFingerprintDigest(value)
	deviceFamily, byDigest := matchSensorFingerprintDigest(digest)
	declaredFamily := declaredSensorFamily(read, decl)
	declaredPhrase := decl.declaredPhrase()

	switch {
	case byDigest && declaredFamily == deviceFamily.id:
		return surviveChannel{"sensor.fingerprint", "传感器器件指纹", layerDevice, surviveAgree,
			"器件指纹登记在 " + deviceFamily.id + " 名下，声明也落在同族"}
	case byDigest && declaredFamily != "" && declaredFamily != deviceFamily.id:
		return surviveChannel{"sensor.fingerprint", "传感器器件指纹", layerDevice, surviveConflict,
			"器件指纹登记在 " + deviceFamily.id + " 名下，声明落在 " + declaredFamily + " 族：" + declaredPhrase}
	case byDigest && declaredFamily == "":
		// 红方壳的形状：器件描述一个字没动（digest 还登记着），声明层改了名字。
		// 声明串为空才放过——那只是没声明，不是声明了别家。
		if strings.TrimSpace(decl.declaredText) == "" {
			return surviveChannel{"sensor.fingerprint", "传感器器件指纹", layerDevice, surviveNoReference,
				"器件指纹登记在 " + deviceFamily.id + " 名下，但这份报告没有声明任何 SoC"}
		}
		return surviveChannel{"sensor.fingerprint", "传感器器件指纹", layerDevice, surviveConflict,
			"器件指纹登记在 " + deviceFamily.id + " 名下，而声明是 " + orNone(decl.declaredText) + "（不在任何登记签名里）"}
	case !byDigest && declaredFamily != "":
		// digest 轴没登记（新机器 / ROM 改了浮点格式）：别名轴命中时看弱证据。
		for _, family := range sensorFingerprintFamilies {
			if family.id == declaredFamily && vendorHitsFamily(vendors, family) {
				return surviveChannel{"sensor.fingerprint", "传感器器件指纹", layerDevice, surviveAgree,
					"声明落在 " + family.id + " 族，器件 vendor 签名一致（digest 轴未登记，弱证据）"}
			}
		}
	}
	return surviveChannel{"sensor.fingerprint", "传感器器件指纹", layerDevice, surviveNoReference,
		"器件指纹的 digest 没有登记（登记了 " + strconv.Itoa(len(sensorFingerprintFamilies)) + " 家），vendor 签名单独不定罪"}
}