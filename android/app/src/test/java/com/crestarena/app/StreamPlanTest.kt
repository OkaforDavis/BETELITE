package com.crestarena.app

import com.crestarena.app.StreamPlan.Codec
import com.crestarena.app.StreamPlan.Input
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import kotlin.math.abs

/**
 * Runs the stream planner through every combination of phone, heat, network,
 * encoder, camera and current quality, and checks the rules hold in each one.
 */
class StreamPlanTest {
    // Video chips: H.264 / VP8 on the chip or not.
    private val chips = listOf(true to true, true to false, false to true, false to false)
    // Phone screens (long x short): old 16:9, 18:9, 19.5:9, 20:9, 20.5:9 and a 1440p flagship.
    private val screens = listOf(1280 to 720, 1440 to 720, 2340 to 1080, 2400 to 1080, 2460 to 1080, 3200 to 1440)
    private val heat = 0..6 // NONE .. SHUTDOWN
    private val uplinks = listOf(0, 250, 400, 700, 1000, 1500, 2500, 6000)
    private val limits = listOf("none", "cpu", "bandwidth")
    private val cameras = listOf(false, true)
    private val prevTiers = -1..StreamPlan.WORST
    private val calm = listOf(0, 31, 61)

    private fun inputs() = sequence {
        for ((h264, vp8) in chips) for ((sl, ss) in screens) for (t in heat) for (u in uplinks)
            for (l in limits) for (c in cameras) for (p in prevTiers) {
                val ch = StreamPlan.chooseCodec(h264, vp8)
                for (k in calm) yield(Triple(h264, vp8, Input(sl, ss, ch.codec, ch.hardware, t, u, l, c, p, k)))
            }
    }

    private fun load(i: Input, tier: Int) = StreamPlan.size(tier, i.screenLong, i.screenShort).let { (w, h) -> w.toLong() * h * StreamPlan.TIERS[tier].second }

    @Test
    fun everyScenario() {
        var scenarios = 0
        var checks = 0
        val failures = mutableListOf<String>()
        fun check(ok: Boolean, what: String, i: Input) { checks++; if (!ok && failures.size < 20) failures += "$what: $i" }

        for ((h264, vp8, i) in inputs()) {
            scenarios++
            val p = StreamPlan.plan(i)
            // Encoder: the chip whenever there is one, H.264 first.
            check(i.hardware == (h264 || vp8), "uses the chip when there is one", i)
            check(!h264 || i.codec == Codec.H264, "H.264 first", i)
            // Shape and size.
            check(p.width % 16 == 0 && p.height % 16 == 0, "sizes the encoder accepts", i)
            check(p.width <= i.screenLong && p.height <= i.screenShort, "never bigger than the screen", i)
            val ar = i.screenLong.toDouble() / i.screenShort
            check(abs(p.width.toDouble() / p.height - ar) / ar < 0.04, "same shape as the screen", i)
            check(p.tier in 0..StreamPlan.WORST && p.fps in setOf(30, 24, 20, 15), "valid tier", i)
            // Heat.
            if (i.thermal >= StreamPlan.THERMAL_MODERATE) check(p.tier >= 1, "hot: not the biggest size", i)
            if (i.thermal >= StreamPlan.THERMAL_SEVERE) check(p.fps <= 20, "very hot: 20 fps or less", i)
            if (i.thermal >= StreamPlan.THERMAL_CRITICAL) check(p.fps <= 15 && p.tier == StreamPlan.WORST, "critical: lightest", i)
            if (!i.hardware) check(p.tier >= 2, "software: light sizes only", i)
            if (i.camera) check(p.tier >= 1, "camera on: not the biggest size", i)
            // Network.
            check(p.kbps >= StreamPlan.MIN_KBPS, "enough data for a picture", i)
            val budget = StreamPlan.budgetKbps(i)
            check(p.kbps <= maxOf(budget, StreamPlan.MIN_KBPS), "never more than the connection carries", i)
            if (i.uplinkKbps > 0 && p.tier < StreamPlan.WORST) check(p.kbps + StreamPlan.AUDIO_KBPS <= i.uplinkKbps * 0.7 + 1, "under 70% of upload", i)
            // Sharpness: a size is only used with enough detail.
            val bits = p.kbps * 1000.0 / (p.width.toLong() * p.height * p.fps)
            if (p.tier < StreamPlan.WORST) check(bits >= 0.06, "not blurry", i)
            // Start and steadiness.
            if (i.prevTier < 0) check(p.tier >= StreamPlan.START, "gentle start", i)
            if (i.prevTier >= 0) {
                check(p.tier >= i.prevTier - 1, "up one step at a time", i)
                if (p.tier < i.prevTier) check(i.calmSecs >= StreamPlan.CALM_SECS_UP && i.limit == "none", "up only when calm", i)
                if (p.tier == 0 && i.prevTier > 0) check(i.calmSecs >= StreamPlan.CALM_SECS_BEST, "best size only after a long calm", i)
                if (i.limit != "none") check(p.tier > i.prevTier || i.prevTier == StreamPlan.WORST, "trouble: step down", i)
            }
            // More heat never means more work.
            if (i.thermal < 6) {
                val hotter = StreamPlan.plan(i.copy(thermal = i.thermal + 1))
                check(load(i, hotter.tier) <= load(i, p.tier), "hotter never heavier", i)
            }
            // A slower connection never means more data.
            val slower = uplinks.filter { it in 1 until i.uplinkKbps }.maxOrNull()
            if (slower != null) check(StreamPlan.plan(i.copy(uplinkKbps = slower)).kbps <= p.kbps, "slower never more data", i)
        }
        println("Stream planner: $scenarios scenarios, $checks checks, ${failures.size} failures")
        assertTrue(failures.joinToString("\n"), failures.isEmpty())
        assertEquals(4 * 6 * 7 * 8 * 3 * 2 * 6 * 3, scenarios)
    }
}
