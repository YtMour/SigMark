package main

// 批 2：六条只读 parameters 的缺口判据 —— graphics / heap / refresh / wifi / codec / sensor。
//
// 为什么这六条一起：它们同样只读 args.Parameters，不读 Hardware / Labels / Gate，也不产
// 扣分；差异只在「比哪两个字段」。放在一个文件里，是因为它们的长度相近、形状完全一致，
// 分成六个文件会让「这批判据长得都一样」这件事反而看不出来。
//
// 关于「一个探针产出两条缺口」的核对结论（本批**没有**这种情况）：任务书举的例子是
// 「heap 与 refresh 同在一个函数里」。实际代码里它们虽然同在 runtime_consistency.go 这一个
// **文件**、共用同一段文件头注释，但仍是**两个独立的函数**（heapLimitFinding /
// refreshModeFinding），各自只返回一条 *scoreUndetermined。所以这里必须登记成**两条**，
// 不能合并——合并会把两次独立调用折叠成一次，改变执行次数与去重语义。
// 其余四条（graphics / wifi / codec / sensor）也都是各一个函数、各一条缺口。
//
// 顺序上的讲究：照抄原内联顺序 graphics → heap → refresh → wifi → codec → sensor。
// heap 必须紧挨在 refresh 前面——顺序守卫专门钉着这一对「同文件不同函数」的相邻关系。

func declarationProbesBatchTwo() []declarationProbe {
	return []declarationProbe{
		// 图形栈自洽：glesVendor 与 glesRenderer 必须指向同一家；probeResult=pass 时
		// 两条读数不能是垃圾。原因码 GRAPHICS_STACK_INCONSISTENT。
		{
			Code: scoreReasonGraphicsStackInconsistent,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := graphicsStackFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// 堆上限：heapAllocated 不可能大于 heapMax（容 1 MiB 舍入）。HEAP_LIMIT_INCONSISTENT。
		{
			Code: scoreReasonHeapLimitInconsistent,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := heapLimitFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// 刷新率：当前 display.refresh 必须落在 display.modes 的某个模式里（容 0.5 Hz）。
		// REFRESH_NOT_IN_MODES。与上一条来自同一个文件，但是**另一次独立调用**。
		{
			Code: scoreReasonRefreshNotInModes,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := refreshModeFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// Wi-Fi 频率：必须落在 2.4/5/6 GHz 的合法区间内。WIFI_FREQUENCY_OUT_OF_BAND。
		{
			Code: scoreReasonWifiFrequencyOutOfBand,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := wifiBandFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// 编解码器厂商：media.avcDecoder 的 c2.<厂商> 前缀必须与 cpu.hardware 的厂商关键字一致。
		// CODEC_VENDOR_MISMATCH。
		{
			Code: scoreReasonCodecVendorMismatch,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := codecVendorFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},

		// 传感器 FIFO：fifoCount 是 count 的子集，不能超过总数。
		// SENSOR_FIFO_COUNT_EXCEEDS_TOTAL。
		{
			Code: scoreReasonSensorFifoCountExceedsTotal,
			Run: func(args declarationArgs) ([]scoreDeduction, []scoreUndetermined) {
				gap := sensorFifoCountFinding(args.Parameters)
				if gap == nil {
					return nil, nil
				}
				return nil, []scoreUndetermined{*gap}
			},
		},
	}
}
