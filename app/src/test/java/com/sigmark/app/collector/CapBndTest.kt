package com.sigmark.app.collector

import com.sigmark.app.model.ReadReason
import com.sigmark.app.model.ValueStatus
import org.junit.Assert.*
import org.junit.Test

// Field set 29: `environment.capBnd`, this process's capability bounding set.
//
// The parser is four lines of Kotlin, which is exactly why it needs a test file. The Go allowlist
// gates the key on field set 29 and the errno clause keeps a denial from 400-ing the upload, but
// none of that means anything if `capBnd()` hands back a value for a file it could not read —
// "we could not look" would be published as a clean reading.
//
// ## What this field actually reports, and what that means for these tests
//
// Every capture carries 0000000000000000. Measured on a Pixel 6 and on LDPlayer 14 through the
// app's own collection, and true of every app-uid process on both machines: an app process is
// forked by zygote with its bounding set cleared. Only init, zygote and the system daemons hold
// a wide set (`000001ffffffffff`).
//
// That matters to the fixtures below. `000001ffffffffff` is *not* an app value — it is what a
// shell reports for itself, and an earlier version of this field wrongly treated it as an
// emulator signature. It is kept here as a parser input (the parser must survive the full width
// of a 64-bit word) and explicitly labelled as such. The value a real capture carries is the
// zero one, and the tests that matter for behaviour assert against that.
//
// Every status sample below is shaped like the real file: `/proc/self/status` separates field
// names from values with a TAB, and the kernel pads CapBnd to sixteen hex digits.

class CapBndTest {

    // What an app process is actually handed, on real hardware and on an emulator alike. This is
    // the value every archived report contains, so it is the one behaviour hangs on.
    private val appProcess = "0000000000000000"

    // Not an app value. initWithCapabilities / zygote / system daemons hold this, and a shell
    // reading its own /proc/self/status reports it — which is the mistake that made an earlier
    // version of this field look like an emulator detector. Kept as a parser input only: the
    // parser must accept a fully-set 64-bit word without truncating it.
    private val systemDaemon = "000001ffffffffff"

    // The AOSP untrusted_app boundary as read from a shell, for the same reason: a parser input,
    // not a claim about what the app gets.
    private val shellBoundary = "00000000000000c0"

    // A realistic /proc/self/status with all four capability lines present, so the test also
    // proves the parser picks CapBnd rather than a sibling. `CapPrm`/`CapEff`/`CapAmb` are given
    // deliberately different values from `CapBnd`.
    private fun status(capBnd: String) = """
        Name:	com.sigmark.app
        Umask:	0077
        State:	S (sleeping)
        Tgid:	10234
        Pid:	10234
        PPid:	812
        TracerPid:	0
        Uid:	10234	10234	10234	10234
        Gid:	10234	10234	10234	10234
        FDSize:	128
        Groups:	3003 9997 20234 50234
        VmPeak:	  4812340 kB
        VmSize:	  4700188 kB
        VmLck:	        0 kB
        VmPin:	        0 kB
        VmHWM:	   412336 kB
        VmRSS:	   298112 kB
        RssAnon:	   91044 kB
        RssFile:	  107020 kB
        RssShmem:	   100048 kB
        VmData:	   812340 kB
        VmStk:	      132 kB
        VmExe:	       16 kB
        VmLib:	   198340 kB
        VmPTE:	     2340 kB
        VmSwap:	        0 kB
        CoreDumping:	0
        THP_enabled:	1
        Threads:	24
        SigQ:	0/16384
        SigPnd:	0000000000000000
        ShdPnd:	0000000000000000
        SigBlk:	0000000000001204
        SigIgn:	0000000000001000
        SigCgt:	00000001800004e8
        CapInh:	0000000000000000
        CapPrm:	$capBnd
        CapEff:	$capBnd
        CapBnd:	$capBnd
        CapAmb:	0000000000000000
        NoNewPrivs:	0
        Seccomp:	2
        Speculation_Store_Bypass:	thread vulnerable
        Cpus_allowed:	ff
        Cpus_allowed_list:	0-7
        Mems_allowed_list:	0
        voluntary_ctxt_switches:	41203
        nonvoluntary_ctxt_switches:	3122
    """.trimIndent()

    // 1. What an app process really reports: zero, Tab-separated, sixteen hex digits, verbatim.
    // This is the case that actually occurs in every capture, so it is the first one tested.
    @Test fun readsTheRecordedAppValue() {
        assertEquals(appProcess, capBnd(status(appProcess)))
    }

    // The parser must also survive the full width of a 64-bit word, which is what init and zygote
    // hold. A parser test, not a statement about what the app is given.
    @Test fun readsAWideBitmapWithoutTruncatingIt() {
        assertEquals(systemDaemon, capBnd(status(systemDaemon)))
    }

    // And the AOSP shell boundary, for the same reason: sixteen characters, two of them set.
    @Test fun readsTheShellBoundaryVerbatim() {
        assertEquals(shellBoundary, capBnd(status(shellBoundary)))
    }

    // 2. Position independence. The line sits in the middle of forty-odd others, between the
    // other three capability lines, which is where it really is. A parser that only worked on a
    // one-line input would pass a naive test and fail on every device.
    @Test fun findsTheLineInTheMiddleOfTheRealFile() {
        val raw = status(appProcess)
        val all = raw.lines()
        assertTrue("fixture must be long enough to be realistic", all.size > 40)
        assertTrue("CapBnd must not be the first line", all.indexOfFirst { it.startsWith("CapBnd:") } > 10)
        assertEquals(appProcess, capBnd(raw))
    }

    // It must read CapBnd, not one of its three siblings. CapEff is the effective set: an app can
    // hold a wide effective set under a narrow bounding set (and a narrow one under a wide
    // bounding set), so confusing the two would price a fact the rule does not describe.
    @Test fun readsTheBoundingSetAndNotItsSiblings() {
        val raw = """
            CapPrm:	$systemDaemon
            CapEff:	$systemDaemon
            CapBnd:	$appProcess
            CapAmb:	$systemDaemon
        """.trimIndent()
        assertEquals(appProcess, capBnd(raw))
    }

    // 3. The file itself was not read. This is the case that must never become a number: a null
    // here is what carries the RESTRICTED status from SafeReader through to the wire.
    @Test fun anUnreadableFileYieldsNoValueAtAll() {
        assertNull(capBnd(null))
        // And specifically not the two tempting stand-ins. Zero is a *legal* bitmap meaning "no
        // capabilities", so publishing it for an unread file would be a fabricated reading that
        // looks clean — worse than a visible gap.
        assertNotEquals("0", capBnd(null))
        assertNotEquals("", capBnd(null))
    }

    // 4. Readable, but the line is not there. A status file that parsed fine and simply has no
    // CapBnd (an ancient kernel, or a sanitised /proc) is a gap, not a zero.
    @Test fun aStatusWithoutTheLineYieldsNoValue() {
        val raw = """
            Name:	com.sigmark.app
            TracerPid:	0
            CapEff:	00000000000000c0
        """.trimIndent()
        assertNull(capBnd(raw))
    }

    // 5. The line is present but carries nothing. `CapBnd:` and `CapBnd:\t` are both "the kernel
    // printed the label and then stopped" — an empty string is not a bitmap of zero.
    @Test fun anEmptyValueYieldsNoValue() {
        assertNull(capBnd("CapBnd:\n"))
        assertNull(capBnd("CapBnd:\t\n"))
        assertNull(capBnd("CapBnd:"))
        assertNull(capBnd("CapBnd:   "))
        // Distinct from a genuine all-zero bitmap, which is a real reading and must survive.
        assertEquals("0000000000000000", capBnd("CapBnd:\t0000000000000000\n"))
    }

    // 6. Format validation happens in the collector, not only on the server. This is a
    // deliberate choice and the test states it: an unparsable value becomes INVALID_VALUE on the
    // wire (see the chain test below), which is honest, whereas passing "zzzz" through would ask
    // the server to decide what the device meant.
    @Test fun rejectsAnythingThatIsNotAHexBitmap() {
        assertNull(capBnd("CapBnd:\tzzzz\n"))
        assertNull("a 0x prefix is not the kernel's format", capBnd("CapBnd:\t0x00000000000000c0\n"))
        assertNull("a negative is not a bitmap", capBnd("CapBnd:\t-0000000000000c0\n"))
        assertNull(capBnd("CapBnd:\t00000000000000g0\n"))
        assertNull("spaces inside the value", capBnd("CapBnd:\t00 00 00 00 00 00 00 c0\n"))
        assertNull(capBnd("CapBnd:\tnone\n"))
        // Wider than a 64-bit word: the kernel has no more than sixteen hex digits, so a longer
        // string is a different structure that happens to start with the right label.
        assertNull(capBnd("CapBnd:\t000000000000000000000000000000c0\n"))
    }

    // 7. Case and padding. The kernel prints lowercase and padded today; neither is guaranteed.
    // The server's `capabilityPopcount` accepts both cases (pinned in score_capbnd_test.go), so
    // the client must not narrow that by rejecting what the server would accept.
    @Test fun acceptsUnpaddedAndUppercaseSpellings() {
        assertEquals("c0", capBnd("CapBnd:\tc0\n"))
        assertEquals("C0", capBnd("CapBnd:\tC0\n"))
        assertEquals("00000000000000C0", capBnd("CapBnd:\t00000000000000C0\n"))
        assertEquals("1FFFFFFFFFF", capBnd("CapBnd:\t1FFFFFFFFFF\n"))
        assertEquals("ffffffffffffffff", capBnd("CapBnd:\tffffffffffffffff\n"))
    }

    // The value is returned as a prefix of the line, so a trailing field on the same line must
    // not be swallowed into the bitmap.
    @Test fun doesNotSwallowTrailingWhitespaceOrNewlines() {
        assertEquals(appProcess, capBnd("CapBnd:\t$appProcess\t\n"))
        assertEquals(appProcess, capBnd("CapBnd:\t$appProcess\nCapEff:\t$appProcess\n"))
        assertEquals(appProcess, capBnd("CapBnd:\t$appProcess\n"))
    }

    // 8. The wire consequence, tested through the same two calls DeviceCollectors uses:
    //     SafeReader.read(source) { capBnd(status) }.explainMissing(INVALID_VALUE, note)
    //
    // This is the assertion that matters most, because it is the one the Go tests cannot make:
    // the server can only price what the row says, and the row says AVAILABLE whenever the
    // transform returned something. So the chain must produce
    //   - AVAILABLE when there is a bitmap,
    //   - UNAVAILABLE/INVALID_VALUE when the file parsed but the line did not,
    //   - RESTRICTED when SafeReader's own read was refused (map() must preserve it).
    @Test fun aParsedBitmapIsAnAvailableReading() {
        val result = SafeReader.read("/proc/self/status") { capBnd(status(appProcess)) }
        assertEquals(ValueStatus.AVAILABLE, result.status)
        assertEquals(appProcess, result.value)
    }

    // Readable file, no usable line: the row must be a gap, and the note must say which gap.
    // `explainMissing` only rewrites NOT_REPORTED, which is exactly the reason `read` produces
    // when its transform returns null — so this also pins that the transform's null is what makes
    // the note reachable at all.
    @Test fun aMissingLineBecomesAnInvalidValueGapRatherThanACleanReading() {
        val note = "/proc/self/status 可读，但其中的 CapBnd 行缺失或不是十六进制位图。"
        for (raw in listOf("Name:\tcom.sigmark.app\n", "CapBnd:\n", "CapBnd:\tzzzz\n")) {
            val result = SafeReader.read("/proc/self/status") { capBnd(raw) }
                .explainMissing(ReadReason.INVALID_VALUE, note)
            assertEquals("raw=$raw", ValueStatus.UNAVAILABLE, result.status)
            assertEquals("raw=$raw", ReadReason.INVALID_VALUE, result.reason)
            assertEquals("raw=$raw", note, result.detail)
            assertNull("raw=$raw", result.value)
        }
    }

    // The refusal path. `map()` is what carries SafeReader's status through the transform, and it
    // must not turn a RESTRICTED read into an empty AVAILABLE one — that conversion would make a
    // denied /proc read look like a device with no capabilities, which is the "unknown rendered
    // as clean" failure the whole field is supposed to avoid.
    @Test fun aRefusedReadStaysRestrictedThroughTheTransform() {
        val refused = ReadResult<String>(
            null, ValueStatus.RESTRICTED, "/proc/self/status",
            "EACCES / errno=13 · Android 文件权限或系统策略拒绝普通应用访问。",
            ReadReason.ACCESS_DENIED, 13)
        val mapped = refused.map(::capBnd)
        assertEquals(ValueStatus.RESTRICTED, mapped.status)
        assertEquals(ReadReason.ACCESS_DENIED, mapped.reason)
        assertEquals(13, mapped.errno)
        assertNull(mapped.value)
        // And the note is not applied to it: a refusal is not a malformed value, and telling the
        // operator "the line was missing" would send them looking at the wrong thing.
        val explained = mapped.explainMissing(ReadReason.INVALID_VALUE, "should not be applied")
        assertEquals(ValueStatus.RESTRICTED, explained.status)
        assertEquals(ReadReason.ACCESS_DENIED, explained.reason)
        assertFalse(explained.detail!!.contains("should not be applied"))
    }

    // Same for the file being absent altogether: a device without /proc/self/status (it is
    // always present on Linux, so this means something upstream broke) must not be reported as
    // an AVAILABLE empty reading either.
    @Test fun anAbsentFileDoesNotBecomeAnAvailableReading() {
        val absent = ReadResult<String>(null, ValueStatus.UNAVAILABLE, "/proc/self/status",
            "ENOENT / errno=2 · 当前设备未暴露该节点或节点所需设备不可用。",
            ReadReason.NODE_MISSING, 2)
        val mapped = absent.map(::capBnd)
        assertEquals(ValueStatus.UNAVAILABLE, mapped.status)
        assertNull(mapped.value)
    }
}
