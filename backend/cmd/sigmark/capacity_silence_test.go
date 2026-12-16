package main

import "testing"

// G4 的守卫：登记表的沉默必须**命名**。
//
// 两个方向：
//  1. 登记表里 capacities 空着的芯片，capacitySilenceReasons 里必须有它的名字——
//     否则看板上一句「没有登记 capacities」把三种沉默印成同一句话；
//  2. 名字表里的键必须在登记表里，且它确实空着——否则名字表变成第二份登记表，
//     哪天有人补了阶梯却忘了删名字，沉默理由会和事实打架。
//
// 补阶梯的纪律也在这里留痕：升为不变量要两份独立样本（DEVICE-LIBRARY §二/§三），
// 所以 2026-11-28 那批六颗全是「单份捕获」；sdm845 是设备树问题；mt6985 是声明壳。
func TestCapacitySilenceIsNamed(t *testing.T) {
	for id, profile := range socProfiles {
		if profile.capacities != "" || profile.cmaMiB != 0 {
			continue
		}
		if capacitySilence(id) == "" {
			t.Errorf("%s 的 capacities/cmaMiB 空着但没有命名沉默；去 capacitySilenceReasons 写一句为什么", id)
		}
	}
	for id := range capacitySilenceReasons {
		profile, ok := socProfiles[id]
		if !ok {
			t.Errorf("命名沉默表里的 %s 不在登记表里", id)
			continue
		}
		if profile.capacities != "" || profile.cmaMiB != 0 {
			t.Errorf("%s 已经有阶梯/CmaTotal 了，沉默理由该删掉", id)
		}
	}
}