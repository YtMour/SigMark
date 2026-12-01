package com.sigmark.app

import com.sigmark.app.lan.AssetKeyBinding
import com.sigmark.app.lan.assetKeyBinding
import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * 安装键绑定判定的回归测试。
 *
 * 这段逻辑没有被测试钉住过一次，而它的失效方式恰恰是最不显眼的：
 * 不崩溃、不报错，只是把两台不同的机器记成同一台。之后所有资产漂移、
 * ROM 复核、核集家族的结论都建在错的前提上——线上的
 * 「三台不同机型共用同一个资产编号」就是这么来的。
 */
class AssetIdentityBindingTest {

    @Test
    fun `盐相同就继续用同一把键`() {
        assertEquals(AssetKeyBinding.KEEP, assetKeyBinding("a" .repeat(64), "a".repeat(64)))
    }

    @Test
    fun `盐不同说明 prefs 被搬到了另一台设备`() {
        assertEquals(AssetKeyBinding.ROTATE, assetKeyBinding("a".repeat(64), "b".repeat(64)))
    }

    @Test
    fun `老安装没有盐时首见即认，不追溯轮换`() {
        // 升级前装过的设备只有 key、没有 salt。若这里判成 ROTATE，
        // 全库资产会在升级当天一次性重排，历史对比全部断掉。
        assertEquals(AssetKeyBinding.ADOPT, assetKeyBinding(null, "b".repeat(64)))
        assertEquals(AssetKeyBinding.ADOPT, assetKeyBinding("   ", "b".repeat(64)))
    }

    @Test
    fun `读不到设备盐时必须保持现状`() {
        // 拿不到证据就不许换键：乱换会把一台真机拆成好几个资产，
        // 比复用更难收拾。失败方向必须指向「不动」。
        assertEquals(AssetKeyBinding.KEEP, assetKeyBinding("a".repeat(64), null))
        assertEquals(AssetKeyBinding.KEEP, assetKeyBinding("a".repeat(64), ""))
        assertEquals(AssetKeyBinding.KEEP, assetKeyBinding(null, null))
    }
}
