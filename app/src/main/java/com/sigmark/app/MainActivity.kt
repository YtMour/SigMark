package com.sigmark.app

// Activity 壳：主题、状态栏配色、导出落盘，以及把 ViewModel 的三个 StateFlow 接到屏幕上。
// 界面正文在 ui/ 下按区块分文件，权限管线在 CollectionPermissions.kt；
// 这里只剩「谁在什么时候调什么」，改界面不用再往下滚一百行找 onCreate。

import android.Manifest
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.provider.Settings
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.result.contract.ActivityResultContracts
import androidx.activity.viewModels
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Shapes
import androidx.compose.material3.darkColorScheme
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.ui.unit.dp
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.toArgb
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.sigmark.app.collector.CapturePlan
import com.sigmark.app.ui.CardColor
import com.sigmark.app.ui.Ink
import com.sigmark.app.ui.MintClover
import com.sigmark.app.ui.SigMarkScreen
import com.sigmark.app.ui.Stroke
import com.sigmark.app.ui.mintCloverTypography
import com.sigmark.app.ui.windowDecorator
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

class MainActivity : ComponentActivity() {
    private val viewModel: MainViewModel by viewModels()
    private var access by mutableStateOf(CollectionAccess(false, false, false, null))
    private var permissionFeedback by mutableStateOf<String?>(null)
    private lateinit var permissions: CollectionPermissionHost
    private var pendingExport: String? = null
    private val createDocument = registerForActivityResult(
        ActivityResultContracts.CreateDocument("application/json")
    ) { uri ->
        val json = pendingExport
        pendingExport = null
        if (uri != null && json != null) {
            try {
                contentResolver.openOutputStream(uri)?.use { stream ->
                    stream.write(json.toByteArray(Charsets.UTF_8))
                } ?: error("打开文件失败")
                Toast.makeText(this, "JSON 报告已保存", Toast.LENGTH_SHORT).show()
            } catch (e: Exception) {
                Toast.makeText(this, "导出失败：${e.javaClass.simpleName}", Toast.LENGTH_LONG).show()
            }
        }
    }

    override fun onResume() {
        super.onResume()
        val current = CollectionAccess.read(this)
        if (access != current) {
            access = current
            viewModel.refreshForAccessChange()
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // 权限流程整块在 CollectionPermissionHost 里；这里只给两个写入点和一个刷新点。
        // 必须在 onCreate 注册：registerForActivityResult 晚于 STARTED 会直接抛异常。
        permissions = CollectionPermissionHost(
            this,
            onAccess = { access = it },
            onFeedback = { permissionFeedback = it },
            onRefresh = { viewModel.refreshForAccessChange() },
        )
        @Suppress("DEPRECATION")
        window.statusBarColor = Ink.toArgb()
        @Suppress("DEPRECATION")
        window.navigationBarColor = Ink.toArgb()
        @Suppress("DEPRECATION")
        window.decorView.systemUiVisibility = 0
        setContent {
            MaterialTheme(
                colorScheme = darkColorScheme(
                    // primary 是 M3 Button 的填充色：EVO 暗面上主按钮是 cobalt 实底白字，
                    // 高亮蓝 #6B98F2 只当强调（链接、指示条、选中描边），不当填充。
                    primary = MintClover.Cta, onPrimary = MintClover.CtaInk,
                    background = Ink, onBackground = MintClover.Text,
                    surface = CardColor, onSurface = MintClover.Ink,
                    surfaceVariant = MintClover.Chip, onSurfaceVariant = MintClover.Text,
                    outline = Stroke,
                ),
                typography = mintCloverTypography,
                // EVO 零装饰：M3 默认形状全是圆角（Button 是整胶囊），
                // 五档形状令牌一起压成 0，组件里不逐个改 shape。
                shapes = Shapes(
                    extraSmall = RoundedCornerShape(0.dp),
                    small = RoundedCornerShape(0.dp),
                    medium = RoundedCornerShape(0.dp),
                    large = RoundedCornerShape(0.dp),
                    extraLarge = RoundedCornerShape(0.dp),
                ),
            ) {
                val state by viewModel.state.collectAsStateWithLifecycle()
                val upload by viewModel.upload.collectAsStateWithLifecycle()
                val saved by viewModel.saved.collectAsStateWithLifecycle()
                val batch by viewModel.batch.collectAsStateWithLifecycle()
                val decorate = windowDecorator()
                val screenState = remember(state, decorate) { state.copy(snapshot = state.snapshot?.let(decorate)) }
                SigMarkScreen(screenState, upload, saved, batch, { viewModel.collectAll(decorate, it) }, viewModel::selectReport, viewModel::removeReport, viewModel::setAssociation,
                    viewModel::setFeedback, viewModel::submitUpload, viewModel::uploadAll, onTestKey = { viewModel.testKey(decorate) }, onRefresh = { viewModel.refresh(refreshRadio = true, decorate = decorate) },
                    onRoute = { viewModel.collectAll(decorate, CapturePlan.NETWORK, it) },
                    onUsb = { viewModel.collectAll(decorate, CapturePlan.USB, usb=it) },
                    onGnss = { viewModel.collectAll(decorate, CapturePlan.GNSS, gnss=it) },
                    access = access, permissionFeedback = permissionFeedback, onCellPermission = {
                    permissions.requestNetworkPermission(Manifest.permission.ACCESS_FINE_LOCATION)
                }, onAppSettings = permissions::openAppSettings, onLocationSettings = {
                    permissions.openDiagnosticSettings(Intent(Settings.ACTION_LOCATION_SOURCE_SETTINGS))
                }, onPhonePermission = {
                    permissions.requestNetworkPermission(Manifest.permission.READ_PHONE_STATE)
                }, onTimelineExport = { json ->
                    pendingExport = json
                    createDocument.launch("SigMark-network-${System.currentTimeMillis()}.json")
                }, onExport = { snapshot ->
                    pendingExport = snapshot.toJson()
                    createDocument.launch("SigMark-${SimpleDateFormat("yyyyMMdd-HHmmss", Locale.US).format(Date(snapshot.collectedAt))}.json")
                }, onIdentityExport = { snapshot ->
                    pendingExport = com.sigmark.app.security.appIdentityJson(snapshot)
                    createDocument.launch("SigMark-identity-${snapshot.collectedAt}.json")
                })
            }
        }
    }
}
