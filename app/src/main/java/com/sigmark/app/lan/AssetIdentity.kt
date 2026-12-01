package com.sigmark.app.lan

import android.content.Context
import android.provider.Settings
import java.net.URI
import java.security.MessageDigest
import java.util.UUID

// App-private preferences; the app explicitly disables Android Backup.
internal fun assetIdentityScope(endpoint: URI) = "${endpoint.host}:${endpoint.port}"

/**
 * 「这份安装键还要不要继续用」的三种判定。
 *
 * 单独抽成枚举与纯函数，是因为它必须能被 JUnit 钉住：这段逻辑一旦错，
 * 后果不是崩溃，而是**资产库静默错位**——两台不同的机器被记成同一台，
 * 之后所有漂移结论、复核结论都建在错的前提上，而且看不出来。
 */
internal enum class AssetKeyBinding {
    /** 设备的盐与记录一致，继续用这把键。 */
    KEEP,

    /** 老版本装过、但没记过盐：首见即认，不追溯轮换。 */
    ADOPT,

    /** 同一份 prefs 出现在另一台设备上（/data 被克隆）：必须换键。 */
    ROTATE,
}

/**
 * 判定规则，四条，顺序不能换：
 *
 *  1. **读不到设备盐 → KEEP**。乱换键的代价是资产碎片化（每台真机被拆成好几份），
 *     比复用更麻烦，所以在拿不到证据时一律不动。这是「失败时保持现状」而非「失败时重置」。
 *  2. **没有历史盐 → ADOPT**。升级前的老安装不追溯轮换，否则全库资产会一次性重排。
 *  3. **盐相同 → KEEP**。
 *  4. **盐不同 → ROTATE**。这是唯一能证明「prefs 被搬到了另一台设备」的信号：
 *     ANDROID_ID 按签名密钥 + 用户隔离，且随 Android Backup 一同被排除，
 *     所以它不会被 /data 克隆或整机镜像带走；克隆后的机器读到的是它自己的值。
 */
internal fun assetKeyBinding(storedSalt: String?, currentSalt: String?): AssetKeyBinding = when {
    currentSalt.isNullOrBlank() -> AssetKeyBinding.KEEP
    storedSalt.isNullOrBlank() -> AssetKeyBinding.ADOPT
    storedSalt == currentSalt -> AssetKeyBinding.KEEP
    else -> AssetKeyBinding.ROTATE
}

internal object AssetIdentity {

    // v4 UUID 的形状校验；读出来的值被改坏（编辑器、备份半写、手工注入）时不能直接当键用。
    private fun validKey(raw: String?): String? = raw?.takeIf { value ->
        runCatching { UUID.fromString(value).let { it.version() == 4 && it.toString() == value } }
            .getOrDefault(false)
    }

    private fun prefs(context: Context) = context.getSharedPreferences("sigmark-lan-asset", Context.MODE_PRIVATE)

    fun optedIn(context: Context, target: URI) = prefs(context).getBoolean("opt:${assetIdentityScope(target)}", false)

    fun saveChoice(context: Context, target: URI, optedIn: Boolean) {
        prefs(context).edit().putBoolean("opt:${assetIdentityScope(target)}", optedIn).apply()
    }

    /**
     * 设备盐：ANDROID_ID 的摘要，**只在本地使用，从不上传**。
     *
     * 选它的理由：
     *  · 它不会被 Android Backup 或 /data 克隆带到另一台机器——而这正是要抓的行为；
     *  · 它按签名密钥 + 用户隔离，不提供全局追踪能力（同一台机器上换个 App 就是另一个值）；
     *  · 它不需要任何权限。
     *
     * 已知破绽：`9774d56d682e549c` 是 Android 2.2 时代一批设备的固定坏值，
     * 出厂就是它，用它判断等于全员相同，所以直接当作「读不到」。
     */
    private fun deviceSalt(context: Context): String? {
        val raw = runCatching {
            Settings.Secure.getString(context.contentResolver, Settings.Secure.ANDROID_ID)
        }.getOrNull()
        if (raw.isNullOrBlank() || raw == "9774d56d682e549c") return null
        val digest = MessageDigest.getInstance("SHA-256").digest(raw.toByteArray(Charsets.UTF_8))
        return digest.joinToString("") { "%02x".format(it) }
    }

    @Synchronized
    fun key(context: Context, target: URI): String {
        val prefs = prefs(context)
        val scope = assetIdentityScope(target)
        val keySlot = "key:$scope"
        val saltSlot = "salt:$scope"
        val retiredSlot = "retired:$scope"

        val currentSalt = deviceSalt(context)
        val storedKey = validKey(prefs.getString(keySlot, null))
        val storedSalt = prefs.getString(saltSlot, null)

        when (assetKeyBinding(storedSalt, currentSalt)) {
            AssetKeyBinding.KEEP -> if (storedKey != null) {
                // 老安装第一次跑到这里没有盐，补记一次（ADOPT 的落地点）。
                if (storedSalt.isNullOrBlank() && !currentSalt.isNullOrBlank()) {
                    prefs.edit().putString(saltSlot, currentSalt).apply()
                }
                return storedKey
            }

            AssetKeyBinding.ADOPT -> if (storedKey != null) {
                if (!currentSalt.isNullOrBlank()) prefs.edit().putString(saltSlot, currentSalt).apply()
                return storedKey
            }

            AssetKeyBinding.ROTATE -> {
                // 换键之前先把旧键记进本地退役名单：这是唯一能事后回答
                // 「这台机器为什么换了资产编号」的线索，且仍然只在本地。
                if (storedKey != null) {
                    val retired = prefs.getStringSet(retiredSlot, emptySet()).orEmpty().toMutableSet()
                    retired.add("$storedKey@${storedSalt.orEmpty()}")
                    prefs.edit().putStringSet(retiredSlot, retired).apply()
                }
            }
        }

        val next = UUID.randomUUID().toString()
        val editor = prefs.edit().putString(keySlot, next)
        if (!currentSalt.isNullOrBlank()) editor.putString(saltSlot, currentSalt)
        check(editor.commit())
        return next
    }
}
