package com.crestarena.app

import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt

/**
 * Picks how the phone's screen is sent (size, frame rate, data rate) from
 * what the phone and network can do right now. Pure logic (no Android), so
 * every combination is checked by StreamPlanTest.
 *
 * Rules, in order of importance:
 *  1. Never make the phone hotter than it is: as Android's heat level rises,
 *     the picture gets smaller and the frame rate lower.
 *  2. Never send more than the connection can carry (that is what freezes
 *     the stream for viewers): stay under 70% of the measured upload speed.
 *  3. Use the phone's video chip (hardware): H.264 first, it is on almost every
 *     phone and every viewer's device can play it without effort.
 *  4. Rather a smaller sharp picture than a big blurry one: a size is only
 *     used if the data rate gives it enough detail.
 *  5. Same shape as the phone screen (no black bars wasting data).
 *  6. Go down at once when there is trouble; go back up one step at a time,
 *     only after a calm spell, so quality doesn't keep jumping.
 */
object StreamPlan {
    /** Long side of the picture and frames per second; index 0 is the best. */
    val TIERS = listOf(1600 to 30, 1280 to 30, 960 to 24, 854 to 20, 640 to 15)
    val WORST = TIERS.lastIndex
    const val START = 1 // start at 1280 wide: sharp, and light enough for a hot phone
    const val MIN_KBPS = 250
    const val AUDIO_KBPS = 64
    const val CAMERA_KBPS = 450
    const val UNKNOWN_UPLINK_BUDGET = 1800
    const val CALM_SECS_UP = 30 // calm time before one step up
    const val CALM_SECS_BEST = 60 // calm time before the best size

    // Android's PowerManager heat levels.
    const val THERMAL_NONE = 0
    const val THERMAL_LIGHT = 1
    const val THERMAL_MODERATE = 2
    const val THERMAL_SEVERE = 3
    const val THERMAL_CRITICAL = 4

    enum class Codec { H264, VP8 }

    data class Choice(val codec: Codec, val hardware: Boolean)

    /** H.264 on the video chip, else VP8 on the chip, else VP8 in software. */
    fun chooseCodec(hwH264: Boolean, hwVp8: Boolean) = when {
        hwH264 -> Choice(Codec.H264, true)
        hwVp8 -> Choice(Codec.VP8, true)
        else -> Choice(Codec.VP8, false)
    }

    data class Input(
        val screenLong: Int,
        val screenShort: Int,
        val codec: Codec,
        val hardware: Boolean, // false also when the chip was expected but WebRTC fell back to software
        val thermal: Int,
        val uplinkKbps: Int, // measured upload speed; 0 = not measured yet
        val limit: String, // WebRTC's qualityLimitationReason: none, cpu, bandwidth, other
        val camera: Boolean,
        val prevTier: Int, // -1 at the start
        val calmSecs: Int, // seconds without heat rise, cpu or bandwidth trouble
    )

    data class Plan(val tier: Int, val width: Int, val height: Int, val fps: Int, val kbps: Int)

    private fun bpp(c: Codec) = if (c == Codec.H264) 0.07 else 0.085

    fun size(tier: Int, screenLong: Int, screenShort: Int): Pair<Int, Int> {
        val long = max(screenLong, screenShort)
        val short = max(1, min(screenLong, screenShort))
        val l = min(TIERS[tier].first, long)
        val w = max(16, l / 16 * 16)
        val h = max(16, (w.toDouble() * short / long).roundToInt() / 16 * 16)
        return w to h
    }

    fun needKbps(tier: Int, i: Input): Int {
        val (w, h) = size(tier, i.screenLong, i.screenShort)
        return (w.toDouble() * h * TIERS[tier].second * bpp(i.codec) / 1000).roundToInt()
    }

    /** Video budget left after sound (and the face camera). */
    fun budgetKbps(i: Input): Int {
        val base = if (i.uplinkKbps > 0) (i.uplinkKbps * 0.7).toInt() - AUDIO_KBPS else UNKNOWN_UPLINK_BUDGET
        return base - (if (i.camera) CAMERA_KBPS else 0)
    }

    /** The best tier allowed by heat, the encoder and the face camera. */
    fun bestAllowed(i: Input): Int {
        var t = when {
            i.thermal >= THERMAL_CRITICAL -> 4
            i.thermal >= THERMAL_SEVERE -> 3
            i.thermal >= THERMAL_MODERATE -> 1
            else -> 0
        }
        if (!i.hardware) t = max(t, 2) // software encoding: 960 wide at 24 fps at most
        if (i.camera) t = max(t, 1) // two videos at once
        return t
    }

    fun plan(i: Input): Plan {
        val budget = budgetKbps(i)
        val best = bestAllowed(i)
        // The best tier that fits the connection.
        var want = WORST
        for (t in best..WORST) if (needKbps(t, i) <= budget) { want = t; break }
        // Trouble right now: one step below where we are.
        if (i.prevTier >= 0 && (i.limit == "cpu" || i.limit == "bandwidth")) want = max(want, min(WORST, i.prevTier + 1))
        val tier = when {
            i.prevTier < 0 -> max(want, START)
            want >= i.prevTier -> want // same or lower: at once
            // Higher: one step, after a calm spell (longer for the best size).
            i.calmSecs >= (if (i.prevTier - 1 == 0) CALM_SECS_BEST else CALM_SECS_UP) -> i.prevTier - 1
            else -> i.prevTier
        }
        val (w, h) = size(tier, i.screenLong, i.screenShort)
        val kbps = max(MIN_KBPS, min(needKbps(tier, i), budget))
        return Plan(tier, w, h, TIERS[tier].second, kbps)
    }
}
