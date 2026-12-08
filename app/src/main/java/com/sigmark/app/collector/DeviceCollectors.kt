package com.sigmark.app.collector

// 原 DeviceCollectors.kt 的**索引**：对外契约（DeviceCollector）已按域拆到
// DeviceCollectorContract.kt，采集调度搬到 DeviceRepository.kt，
// 12 个采集域各自一个文件（SystemCollector.kt、CpuCollector.kt ……）。
// 留这一份短注释而不是删掉文件，是为了让老代码里的 `import ...collector.DeviceCollectors`
// 心智路径还能找到该去哪——本文件不再声明任何类型。
//
// 拆分前后对外的用法完全一致：
//   val collectors: List<DeviceCollector> = listOf(...)   // 组合接口，成员未变
//   DeviceRepository(context).collect(refreshRadio) { ... } // 原样