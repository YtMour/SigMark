package com.sigmark.app.collector

import org.junit.Assert.*
import org.junit.Test

// Field set 28: the kernel OPP ladder.
//
// `scaling_available_frequencies` is the one SoC fingerprint a setprop-level disguise cannot
// reach — it is generated from the device tree at boot — so the value that goes on the wire has
// to be a faithful reduction of what the node says. The reduction is what these tests pin: the
// four lowest frequencies plus the peak, per cluster, semicolon-separated.
//
// The compression is lossy on purpose. A full ladder runs to twenty entries and most of them
// carry no information beyond "this is a smooth curve"; the low four are set by the DTB's OPP
// nodes and are exactly where two SoCs differ even when their peaks coincide.
class CpuFreqTableTest {
    // The real Pixel 6 (gs101) ladders, copied from the measured nodes.
    private val gs101Cpu0 = "300000 574000 738000 930000 1098000 1197000 1328000 1401000 " +
        "1598000 1704000 1803000"
    private val gs101Cpu4 = "400000 553000 696000 799000 910000 1024000 1197000 1328000 " +
        "1491000 1663000 1836000 1999000 2130000 2253000"
    // The real Mi 8 (sdm845) cpu0 ladder, truncated in the capture exactly as measured.
    private val sdm845Cpu0 = "300000 403200 480000 576000 652800 748800 825600 902400 " +
        "979200 1056000 1132800 1228800 1324800 1420800"

    @Test fun keepsTheFourLowestFrequenciesAndThePeak() {
        assertEquals("300000/574000/738000/930000..1803000",
            SafeReader.compressFreqBlock(gs101Cpu0))
        assertEquals("400000/553000/696000/799000..2253000",
            SafeReader.compressFreqBlock(gs101Cpu4))
    }

    // The whole point of keeping the low four: two SoCs can share a round peak and still be
    // told apart by where their ladder starts.
    @Test fun twoSocsWithDifferentLowsDoNotCollide() {
        val gs = SafeReader.compressFreqBlock(gs101Cpu0)!!
        val sd = SafeReader.compressFreqBlock(sdm845Cpu0)!!
        assertNotEquals(gs, sd)
        assertTrue(gs.startsWith("300000/574000/738000/930000"))
        assertTrue(sd.startsWith("300000/403200/480000/576000"))
    }

    // A node that does not parse must become a visible gap, never a confident fingerprint: a
    // half-understood ladder would be compared against the registry and reported as a
    // mismatch, which is a fabricated finding.
    @Test fun malformedLaddersAreRejectedRatherThanGuessed() {
        for (raw in listOf(
            "",                     // empty node
            "1803000",              // one value is not a ladder
            "300000 574000",        // no peak beyond the low four
            "300000 403200 480000 576000", // exactly four: no peak to report, see below
            "574000 300000",        // not ascending
            "300000 300000",        // duplicate step
            "300000 abc 738000",    // non-numeric
            "300000 574000 738000 930000 0",      // zero frequency
            "300000 574000 738000 930000 99999999999", // beyond any real kHz value
        )) {
            assertNull("compressFreqBlock($raw) must not produce a value", SafeReader.compressFreqBlock(raw))
        }
    }

    // Whitespace in the node is normal (trailing newline, occasional tabs); it must not change
    // the fingerprint, or the same device would report two different values across captures.
    @Test fun whitespaceDoesNotChangeTheFingerprint() {
        val expected = SafeReader.compressFreqBlock(gs101Cpu0)
        assertEquals(expected, SafeReader.compressFreqBlock("  $gs101Cpu0\n"))
        assertEquals(expected, SafeReader.compressFreqBlock(gs101Cpu0.replace(" ", "\t")))
        assertEquals(expected, SafeReader.compressFreqBlock(gs101Cpu0.replace(" ", "\n")))
    }

    // Exactly four entries. This used to be emitted as "a/b/c/d" on the theory that the peak was
    // already inside the low four. That was a wire-contract bug rather than a style choice: the
    // server's parser only accepts "<four lows>..<peak>", so a four-entry node would have gone out
    // as an unparsable value and been reported to the operator as an incomparable reading — a gap
    // invented by the collector. Fewer than five ascending entries is now a gap the score layer
    // can see, not a malformed string.
    @Test fun aFourEntryLadderIsAGapRatherThanAnUnparsableValue() {
        assertNull(SafeReader.compressFreqBlock("300000 403200 480000 576000"))
        // And the smallest ladder that does satisfy the wire contract still works.
        assertEquals("300000/403200/480000/576000..652800",
            SafeReader.compressFreqBlock("300000 403200 480000 576000 652800"))
    }
}
