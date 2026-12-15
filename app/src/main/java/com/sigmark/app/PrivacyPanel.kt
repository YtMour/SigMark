package com.sigmark.app

// 隐私说明（ROADMAP L2 的第一件）：这一页回答「装了这个 App 会怎样」。
//
// 为什么值一页：报告发出去之后，读的人（后台、ROM 团队、审计）和装的人（测试机主人）
// 看的是同一条链的两端，中间「采了什么、发到哪、留多久、谁能删」散在仓库文档里，
// 手机上只有零散的权限解释弹层。硬门槛不是功能而是交付：没有这一页，
// release 包递出去就是一台「会往外发设备指纹的黑盒」。
//
// 写法纪律：只写**这条链真正做的事**。不写「不采集任何隐私」这种大而空的话——
// 采集面是 12 类参数， identifiers 一节点名唯一的标识符（安装键）与它唯一的
// 本地盐（ANDROID_ID 摘要，从不上传），控制一节点名三个开关（上传、关联、删除副本）。
// 服务器地址与版本是活值：没传 SIGMARK_LAN_URL 的构建就老实说「纯离线」。

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import com.sigmark.app.lan.LanFieldSetVersion
import com.sigmark.app.ui.Muted
import com.sigmark.app.ui.Space

@Composable
internal fun PrivacyPanel(close: () -> Unit) {
    val origin = BuildConfig.LAN_ORIGIN
    AlertDialog(onDismissRequest = close, title = { Text("隐私说明") }, text = {
        Column(Modifier.verticalScroll(rememberScrollState()).heightIn(max = 470.dp)) {
            Text("采什么", style = MaterialTheme.typography.titleSmall)
            Text("12 类参数、应用视角：系统声明（Build）、系统属性、/proc 与 /sys 节点、Settings、蜂窝与无线缓存、传感器清单、安装与签名信息等。普通应用读不到的记「受限 / 无数据」并写明原因，不用特权上下文冒充应用能读到的值。不含 IMEI、序列号、MAC、其他应用清单，也不读坐标。",
                style = MaterialTheme.typography.bodyMedium)
            Spacer(Modifier.height(Space.Sm))
            Text("标识符", style = MaterialTheme.typography.titleSmall)
            Text("唯一接近标识符的是安装键：随机 v4 UUID，一次安装、一台服务器一个，只在上传时勾了「关联」才随报告发出。另有一个设备盐（ANDROID_ID 的 SHA-256 摘要）用于安装键的本地绑定校验，从不上传。",
                style = MaterialTheme.typography.bodyMedium)
            Spacer(Modifier.height(Space.Sm))
            Text("发到哪、留多久", style = MaterialTheme.typography.titleSmall)
            Text("报告先落本机报告库（lan-samples.db，按服务器地址分库），点「上传报告」确认后才发送，没有后台自动上传。服务器侧默认长期保留，管理员可软删进回收站；本机副本可在报告库逐行删除，删除不影响服务器已收到的部分。",
                style = MaterialTheme.typography.bodyMedium)
            Spacer(Modifier.height(Space.Sm))
            Text("控制开关", style = MaterialTheme.typography.titleSmall)
            Text("上传：每份报告一次手动确认。关联：上传时选择是否带安装键。删除：本机副本与服务器回收站各自独立。「检查更新」只读构建中心的当前版本，不上传任何东西。",
                style = MaterialTheme.typography.bodyMedium)
            Spacer(Modifier.height(Space.Md))
            Text("本次构建", style = MaterialTheme.typography.titleSmall)
            Text("应用 ${BuildConfig.VERSION_NAME}（${BuildConfig.VERSION_CODE}）\n字段集 $LanFieldSetVersion\n服务器 ${origin.ifEmpty { "未配置 · 纯离线构建" }}",
                style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace), color = Muted)
        }
    }, confirmButton = { TextButton(onClick = close) { Text("关闭") } })
}