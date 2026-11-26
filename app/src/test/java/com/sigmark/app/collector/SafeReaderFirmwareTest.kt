package com.sigmark.app.collector

import com.sigmark.app.model.ReadReason
import com.sigmark.app.model.ValueStatus
import org.junit.Assert.*
import org.junit.Test

// Field set 27 firmware channels. Both readers answer a question that a property cannot:
// DMI is a firmware table that ARM handsets never register, and the virtio module list is
// the kernel's own record of paravirtualised drivers.
//
// The one rule that matters in both: "could not read it" must never collapse into
// "there is nothing there". A denied or failed read is a gap in the report, not a clean
// bill of health, and these tests pin that distinction down.
class SafeReaderFirmwareTest {
    private val dmiNodes = listOf(
        SafeReader.Node.DMI_PRODUCT_NAME,
        SafeReader.Node.DMI_SYS_VENDOR,
        SafeReader.Node.DMI_BOARD_NAME,
    )

    private fun absent() = ReadResult<String>(null, ValueStatus.UNAVAILABLE, "fixture",
        reason = ReadReason.NODE_MISSING)

    private fun denied() = ReadResult<String>(null, ValueStatus.RESTRICTED, "fixture",
        reason = ReadReason.ACCESS_DENIED, errno = 13)

    private fun failed() = ReadResult<String>(null, ValueStatus.ERROR, "fixture",
        reason = ReadReason.READ_FAILED)

    private fun present(value: String) = ReadResult(value, ValueStatus.AVAILABLE, "fixture")

    // Case 1: the handset answer. Every DMI node is ENOENT, which is a real observation
    // ("this device has no DMI table"), so it must be AVAILABLE with the value "none"
    // rather than a gap.
    @Test fun allDmiNodesMissingIsTheHandsetAnswerNone() {
        val result = SafeReader.dmiIdentity { absent() }
        assertEquals("none", result.value)
        assertEquals(ValueStatus.AVAILABLE, result.status)
        assertNull(result.reason)
    }

    // Case 2: every node denied. Nothing was learned, so the value must be null and the
    // item must not be presented as a handset.
    //
    // Measured status is RESTRICTED with ACCESS_DENIED and the errno carried through, not
    // NOT_REPORTED: the gap keeps the denial's own metadata so the report can say "we were
    // blocked" instead of "nothing was reported".
    @Test fun allDmiNodesDeniedIsAGapNotTheHandsetAnswer() {
        val result = SafeReader.dmiIdentity { denied() }
        assertNull(result.value)
        assertEquals(ValueStatus.RESTRICTED, result.status)
        assertEquals(ReadReason.ACCESS_DENIED, result.reason)
        assertEquals(13, result.errno)
        assertNotEquals("none", result.value)
    }

    // Case 3: a partial read. A present node keeps its value, an absent one leaves an
    // empty slot, a denied one leaves "?", and the slots stay in product,vendor,board
    // order so a reader can tell which node said what.
    @Test fun partialDmiReadKeepsNodeOrderAndMarksEachSlot() {
        val byNode = mapOf(
            SafeReader.Node.DMI_PRODUCT_NAME to present("VirtualBox"),
            SafeReader.Node.DMI_SYS_VENDOR to denied(),
            SafeReader.Node.DMI_BOARD_NAME to absent(),
        )
        val result = SafeReader.dmiIdentity { byNode.getValue(it) }
        assertEquals("VirtualBox,?,", result.value)
        assertEquals(ValueStatus.AVAILABLE, result.status)
    }

    // Case 3b: a single present node is still an answer, not a gap.
    @Test fun onePresentDmiNodeIsEnoughToReport() {
        val byNode = mapOf(
            SafeReader.Node.DMI_PRODUCT_NAME to present("QEMU"),
            SafeReader.Node.DMI_SYS_VENDOR to absent(),
            SafeReader.Node.DMI_BOARD_NAME to absent(),
        )
        assertEquals("QEMU,,", SafeReader.dmiIdentity { byNode.getValue(it) }.value)
    }

    // Case 4: the emulator answer. A successful listing whose entries hit the
    // paravirtualised prefixes is reported as a comma-separated name list.
    @Test fun virtualModuleListingReportsEveryHit() {
        val modules = listOf("virtio_blk", "ext4", "virtio_gpu", "virtio_net",
            "virtio_pci", "virtio_pci_modern_dev")
        val result = SafeReader.virtualDeviceModules {
                _, _ -> ReadResult(modules, ValueStatus.AVAILABLE, "/sys/module")
        }
        assertEquals("virtio_blk,virtio_gpu,virtio_net,virtio_pci,virtio_pci_modern_dev", result.value)
        assertEquals(ValueStatus.AVAILABLE, result.status)
    }

    // Case 4b: prefix matching is case-insensitive and covers the other hypervisor
    // families, because the kernel appends suffixes (vboxguest, goldfish_pipe).
    //
    // The match is deliberately a plain prefix test, so a name that merely starts with
    // "virtio" matches too (here: "virtio-blk-ish"). That is the intended trade-off — the
    // kernel's real suffixes cannot be enumerated in advance — and it fails in the safe
    // direction: an extra hit is visible in the report, whereas a missed hit would be a
    // false clean result.
    @Test fun virtualModuleMatchIsPrefixBasedAndCaseInsensitive() {
        val modules = listOf("VBoxGuest", "goldfish_pipe", "ranchu_console", "qemu_fw_cfg",
            "usbcore", "virtio-blk-ish")
        val result = SafeReader.virtualDeviceModules {
                _, _ -> ReadResult(modules, ValueStatus.AVAILABLE, "/sys/module")
        }
        assertEquals("VBoxGuest,goldfish_pipe,ranchu_console,qemu_fw_cfg,virtio-blk-ish", result.value)
    }

    // Case 5: a listing that succeeded and matched nothing is the handset answer, and it
    // is a real value. This is the only path that may say "none".
    @Test fun successfulListingWithNoHitIsTheHandsetAnswerNone() {
        val modules = listOf("ext4", "binder_linux", "usbcore")
        val result = SafeReader.virtualDeviceModules {
                _, _ -> ReadResult(modules, ValueStatus.AVAILABLE, "/sys/module")
        }
        assertEquals("none", result.value)
        assertEquals(ValueStatus.AVAILABLE, result.status)
    }

    // Case 6 (the most important one): a denied listing must stay a gap. /sys/module
    // exists on a phone and on an emulator alike, so EACCES says nothing about what is
    // inside it. Reporting "none" here would be a false clean result.
    @Test fun deniedModuleListingIsAGapAndNeverNone() {
        val result = SafeReader.virtualDeviceModules {
                _, _ -> ReadResult(null, ValueStatus.RESTRICTED, "/sys/module",
                    reason = ReadReason.ACCESS_DENIED, errno = 13)
        }
        assertNull(result.value)
        assertEquals(ValueStatus.RESTRICTED, result.status)
        assertEquals(ReadReason.ACCESS_DENIED, result.reason)
        assertEquals(13, result.errno)
        assertNotEquals("none", result.value)
        assertTrue(result.detail!!.contains("无法据此断言"))
    }

    // Case 6b: an unexpected read error is a gap too, and keeps its own status so the
    // report does not present it as a permission denial.
    @Test fun failedModuleListingIsAGapAndKeepsItsOwnStatus() {
        val result = SafeReader.virtualDeviceModules {
                _, _ -> ReadResult(null, ValueStatus.ERROR, "/sys/module", reason = ReadReason.READ_FAILED)
        }
        assertNull(result.value)
        assertEquals(ValueStatus.ERROR, result.status)
        assertEquals(ReadReason.READ_FAILED, result.reason)
    }

    // Bug guard (field set 27 fix): dmiIdentity() used to fold a failed read into "none".
    // An ERROR counted as neither present nor denied, so three failing nodes produced the
    // handset answer — the exact "restricted read becomes a clean bill of health" collapse
    // that the method's own comment forbids.
    //
    // Before the fix this returned "none"/AVAILABLE; after it returns null, which is the
    // only thing that matters here. The status is now the read error's own ERROR, carried
    // through instead of collapsing to NOT_REPORTED.
    @Test fun allDmiNodesFailingIsAGapNotTheHandsetAnswerNone() {
        val result = SafeReader.dmiIdentity { failed() }
        assertNull(result.value)
        assertEquals(ValueStatus.ERROR, result.status)
        assertEquals(ReadReason.READ_FAILED, result.reason)
        assertNotEquals("none", result.value)
        assertNotEquals(ValueStatus.AVAILABLE, result.status)
        assertFalse(result.detail!!.contains("三个都不存在时返回 none"))
        assertTrue(result.detail!!.contains("不能据此断言本机没有 DMI 表"))
    }

    // The fix must not over-reach: one node failing while another reports a value still
    // yields the value, with an empty slot for the failed node.
    @Test fun oneDmiNodeFailingStillReportsThePresentOne() {
        val byNode = mapOf(
            SafeReader.Node.DMI_PRODUCT_NAME to present("VirtualBox"),
            SafeReader.Node.DMI_SYS_VENDOR to failed(),
            SafeReader.Node.DMI_BOARD_NAME to present("VirtualBox"),
        )
        assertEquals("VirtualBox,,VirtualBox", SafeReader.dmiIdentity { byNode.getValue(it) }.value)
    }

    // Mixed denial and failure with nothing present is still a gap, not "none". The denial
    // wins the metadata because "we were blocked" is more informative than "it threw".
    @Test fun mixedDeniedAndFailedDmiReadsAreAGap() {
        val byNode = mapOf(
            SafeReader.Node.DMI_PRODUCT_NAME to denied(),
            SafeReader.Node.DMI_SYS_VENDOR to failed(),
            SafeReader.Node.DMI_BOARD_NAME to absent(),
        )
        val result = SafeReader.dmiIdentity { byNode.getValue(it) }
        assertNull(result.value)
        assertEquals(ValueStatus.RESTRICTED, result.status)
        assertEquals(ReadReason.ACCESS_DENIED, result.reason)
        assertEquals(13, result.errno)
        assertFalse(result.detail!!.contains("三个都不存在时返回 none"))
    }

    // One denied node among ENOENT siblings is still a gap: the denied node might have been
    // the one that said "VirtualBox", so "none" would be a guess dressed as an answer.
    @Test fun oneDeniedDmiNodeAmongMissingOnesIsStillAGap() {
        val byNode = mapOf(
            SafeReader.Node.DMI_PRODUCT_NAME to denied(),
            SafeReader.Node.DMI_SYS_VENDOR to absent(),
            SafeReader.Node.DMI_BOARD_NAME to absent(),
        )
        val result = SafeReader.dmiIdentity { byNode.getValue(it) }
        assertNull(result.value)
        assertEquals(ValueStatus.RESTRICTED, result.status)
        assertEquals(ReadReason.ACCESS_DENIED, result.reason)
        assertEquals(13, result.errno)
    }

    // The gap's detail must never reuse the handset wording, in any of the gap shapes.
    @Test fun gapDetailNeverClaimsTheHandsetAnswer() {
        val shapes = listOf(
            "all denied" to { _: SafeReader.Node -> denied() },
            "all failed" to { _: SafeReader.Node -> failed() },
            "mixed" to { node: SafeReader.Node ->
                if (node == SafeReader.Node.DMI_PRODUCT_NAME) denied() else failed()
            },
        )
        for ((label, reader) in shapes) {
            val result = SafeReader.dmiIdentity(reader)
            assertNull("$label should be a gap", result.value)
            val detail = result.detail.orEmpty()
            assertFalse("$label leaked the handset wording: $detail",
                detail.contains("三个都不存在时返回 none"))
            assertTrue("$label should explain the gap: $detail",
                detail.contains("不能据此断言本机没有 DMI 表"))
        }
    }

    // The three nodes are read as one item and in a fixed order, so the reader is always
    // handed product_name, sys_vendor, board_name — never a caller-supplied path.
    @Test fun dmiReadsTheThreeFixedNodesInOrder() {
        val asked = mutableListOf<SafeReader.Node>()
        SafeReader.dmiIdentity { asked += it; absent() }
        assertEquals(dmiNodes, asked)
        assertEquals("/sys/class/dmi/id/product_name", dmiNodes[0].path)
        assertEquals("/sys/class/dmi/id/sys_vendor", dmiNodes[1].path)
        assertEquals("/sys/class/dmi/id/board_name", dmiNodes[2].path)
    }

    // The module listing is asked for the fixed /sys/module root with the production
    // entry ceiling, so an oversized directory cannot stall the capture.
    @Test fun virtualModulesListsTheFixedRootWithTheProductionCeiling() {
        var askedPath: String? = null
        var askedCeiling: Int? = null
        SafeReader.virtualDeviceModules { path, ceiling ->
            askedPath = path
            askedCeiling = ceiling
            ReadResult(emptyList(), ValueStatus.AVAILABLE, path)
        }
        assertEquals("/sys/module", askedPath)
        assertEquals(512, askedCeiling)
    }
}
