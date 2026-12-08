package com.sigmark.app

// 采集权限管线：三个 ActivityResult launcher、授权历史、设置页兜底、权限路由判断。
// 拆出来的理由：这一块只跟平台打交道（SharedPreferences、rationale、Intent），
// 一行 Compose 都不涉及；留在 MainActivity 里会把 Activity 撑到 130 行以上，
// 而且权限流程出错时要翻过整个界面代码才能找到它。
// registerForActivityResult 必须在 Activity 进入 STARTED 之前完成，所以由 MainActivity
// 在 onCreate 里构造，构造处离使用处最近。

import android.Manifest
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.provider.Settings
import androidx.activity.ComponentActivity
import androidx.activity.result.contract.ActivityResultContracts

internal class CollectionPermissionHost(
    private val activity: ComponentActivity,
    private val onAccess: (CollectionAccess) -> Unit,
    private val onFeedback: (String?) -> Unit,
    private val onRefresh: () -> Unit,
) {
    private val permissionHistory by lazy {
        activity.getSharedPreferences("network-permission-rationales", Context.MODE_PRIVATE)
    }

    private val cellPermission = activity.registerForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
        onAccessResult(Manifest.permission.ACCESS_FINE_LOCATION)
    }
    private val diagnosticSettings = activity.registerForActivityResult(ActivityResultContracts.StartActivityForResult()) {
        onAccess(CollectionAccess.read(activity))
        onFeedback(null)
        onRefresh()
    }
    private val phonePermission = activity.registerForActivityResult(ActivityResultContracts.RequestPermission()) {
        onAccessResult(Manifest.permission.READ_PHONE_STATE)
    }

    private fun onAccessResult(permission: String) {
        val access = CollectionAccess.read(activity)
        onAccess(access)
        if (activity.shouldShowRequestPermissionRationale(permission))
            permissionHistory.edit().putBoolean(permission, true).apply()
        onFeedback(when (permission) {
            Manifest.permission.ACCESS_FINE_LOCATION -> when {
                access.fine -> if (access.location == false) "精确位置已授权；小区参数还需要开启系统位置。" else "精确位置已授权，正在更新采集列表。"
                access.coarse -> "当前只允许大致位置。查看小区频段需要精确位置，可在应用权限设置中调整。"
                else -> "精确位置未授权，基础采集仍可使用。"
            }
            else -> if (access.phone) "电话状态已授权，正在更新采集列表。" else "电话状态未授权，基础采集仍可使用。"
        })
        onRefresh()
    }

    fun openDiagnosticSettings(intent: Intent) {
        try { diagnosticSettings.launch(intent) }
        catch (_: ActivityNotFoundException) {
            onFeedback("当前系统未提供此设置入口，请从系统设置手动打开。")
        } catch (_: SecurityException) {
            onFeedback("当前系统拒绝打开此页面，请从系统设置手动进入。")
        }
    }

    fun openAppSettings() = openDiagnosticSettings(
        Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.fromParts("package", activity.packageName, null)))

    fun requestNetworkPermission(permission: String) {
        val access = CollectionAccess.read(activity)
        onAccess(access)
        val route = permissionRoute(
            granted = activity.checkSelfPermission(permission) == android.content.pm.PackageManager.PERMISSION_GRANTED,
            wasDenied = permissionHistory.getBoolean(permission, false),
            rationale = activity.shouldShowRequestPermissionRationale(permission),
            approximateOnly = permission == Manifest.permission.ACCESS_FINE_LOCATION && !access.fine && access.coarse,
        )
        when (route) {
            PermissionRoute.RECHECK -> onRefresh()
            PermissionRoute.SETTINGS -> openAppSettings()
            PermissionRoute.REQUEST -> {
                if (permission == Manifest.permission.ACCESS_FINE_LOCATION)
                    cellPermission.launch(arrayOf(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION))
                else phonePermission.launch(Manifest.permission.READ_PHONE_STATE)
            }
        }
    }
}
