package main

import (
	"strconv"
	"strings"
)

// 传感器数量关系：支持 FIFO 批处理的传感器数不可能超过传感器总数。
//
// ## 为什么这条成立
//
// `sensors.count` 是 `SensorManager.getSensorList(TYPE_ALL)` 的长度；
// `sensors.fifoCount` 是其中 `getFifoMaxEventCount() > 0` 的个数。
// **子集关系**，不是统计规律——`fifoCount > count` 在真机上不可能出现。
//
// 实测（库里 5 份报告）：
//
//	count=35, fifoCount=29   ✓
//	count=37, fifoCount=31   ✓
//
// 两份都满足，且不是「全有或全无」的平凡情形（29/35、31/37 都是真子集）——
// 这说明它对真实设备是有区分力的，不是那种「永远成立所以永远沉默」的判据。
//
// ## 口径：只记缺口，不扣分
//
// 它证明「这份报告的传感器统计自相矛盾」，不证明「设备是假的」。
// 改写 `sensors.count` 来伪造机型档次（旗舰机传感器多），是最省事的手法之一，
// 而 `fifoCount` 往往不会跟着改。
func sensorFifoCountFinding(parameters []Parameter) *scoreUndetermined {
	total, okTotal := parseSensorCount(parameterValue(parameters, "sensors.count"))
	fifo, okFifo := parseSensorCount(parameterValue(parameters, "sensors.fifoCount"))
	if !okTotal || !okFifo {
		return nil
	}
	if fifo <= total {
		return nil
	}
	return &scoreUndetermined{
		Axis: axisDeclaration, Keys: []string{"sensors.count", "sensors.fifoCount"},
		Reason: scoreReasonSensorFifoCountExceedsTotal,
	}
}

// parseSensorCount 读 `35` / `35 个`。
func parseSensorCount(raw string) (int, bool) {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return 0, false
	}
	value, err := strconv.Atoi(fields[0])
	if err != nil || value < 0 {
		return 0, false
	}
	return value, true
}
