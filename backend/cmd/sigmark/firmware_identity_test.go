package main

// 通道十二（firmware.identity）的状态回归。
//
// 口径照打分侧的 firmwareVirtualDeductions 搬：DMI 双向（none=真机正面回答、
// 命中=模拟器）、virtio 单向（只能定罪）、hypervisor flag 带护栏只进冲突侧。
// 用例五份：真机 agree、雷电 conflict（DMI+virtio 双响）、全缺 unread、
// 只缺 virtio 的 agree 带注、hypervisor 护栏。
import (
	"strings"
	"testing"
)

func TestFirmwareIdentityChannel(t *testing.T) {
	cases := []struct {
		name     string
		dmi      string
		virtio   string
		feats    string
		want     string
		contains string
	}{
		{
			name:     "真机形状 agree",
			dmi:      "none",
			virtio:   "none",
			feats:    "fp asic hwmode sha1",
			want:     surviveAgree,
			contains: "真机形状：DMI 类没注册、virtio 模块没加载",
		},
		{
			name:     "雷电双响 conflict",
			dmi:      "DMI: LENOVO 80TK Lenovo ZUI",
			virtio:   "virtio_blk virtio_net virtio_rng",
			feats:    "fp asic hypervisor abx",
			want:     surviveConflict,
			contains: "固件暴露 DMI 标识表",
		},
		{
			name:     "两条都缺 unread 进缺口",
			dmi:      "",
			virtio:   "",
			feats:    "",
			want:     surviveUnread,
			contains: "都没读到",
		},
		{
			name:     "只缺 virtio 的 agree 带注",
			dmi:      "none",
			virtio:   "",
			feats:    "fp asic",
			want:     surviveAgree,
			contains: "virtualModules 这次没读到",
		},
		{
			name:     "hypervisor 护栏只进冲突侧",
			dmi:      "none",
			virtio:   "none",
			feats:    "fp asic hypervisor abx",
			want:     surviveConflict,
			contains: "cpuinfo flags 有 hypervisor",
		},
	}
	for _, c := range cases {
		values := map[string]string{}
		if c.dmi != "" {
			values["system.dmiIdentity"] = c.dmi
		}
		if c.virtio != "" {
			values["system.virtualModules"] = c.virtio
		}
		if c.feats != "" {
			values["cpu.features"] = c.feats
		}
		report := surviveOf(surviveFixture(values), "Mystery")
		channel := channelByKey(report, "firmware.identity")
		if channel.State != c.want {
			t.Errorf("%s：状态 = %q，想要 %q（detail=%s）", c.name, channel.State, c.want, channel.Detail)
		}
		if !strings.Contains(channel.Detail, c.contains) {
			t.Errorf("%s：detail 里没有 %q：\n%s", c.name, c.contains, channel.Detail)
		}
	}
}

// 全缺时通道进缺口清单：S 板缺口清单多一行「这次没带 DMI 读数」，不是消失。
func TestFirmwareIdentityMissingIsAGap(t *testing.T) {
	report := surviveOf(surviveFixture(map[string]string{
		"system.model": "NE2213", "system.device": "lemonadep", "cpu.cpuParts": kernelTrustSm8450Parts,
	}), "NE2213")
	found := false
	for _, gap := range report.Gaps {
		if gap == "firmware.identity" {
			found = true
		}
	}
	if !found {
		t.Fatalf("unread 的固件通道必须进缺口清单，got %v", report.Gaps)
	}
}
