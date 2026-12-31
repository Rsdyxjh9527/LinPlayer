package xyz.linplayer.app.ui.player

import android.net.TrafficStats
import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.TrackSelectionOverride
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.ExoPlayer
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonElement
import xyz.linplayer.app.data.AppState
import xyz.linplayer.app.data.arr
import xyz.linplayer.app.data.bool
import xyz.linplayer.app.data.obj
import xyz.linplayer.app.data.str
import xyz.linplayer.shared.BuildConfig
import java.net.HttpURLConnection
import java.net.URL

private const val LIBASS_FONTS_DIR = "/system/fonts"
private const val EXO_TRACK_OFF = "lp:off"

suspend fun sampleNetSpeed(onText: (String) -> Unit) {
    var last = TrafficStats.getTotalRxBytes()
    var lastAt = System.nanoTime()
    if (last == TrafficStats.UNSUPPORTED.toLong()) return
    while (true) {
        delay(1000)
        val now = TrafficStats.getTotalRxBytes()
        val at = System.nanoTime()
        if (now == TrafficStats.UNSUPPORTED.toLong()) return
        onText(fmtSpeed(now - last, at - lastAt))
        last = now
        lastAt = at
    }
}

fun fmtSpeed(bytes: Long, nanos: Long): String {
    if (nanos <= 0L || bytes < 0L) return ""
    val bps = bytes * 1_000_000_000.0 / nanos
    return when {
        bps >= 1024 * 1024 -> "%.1f MB/s".format(bps / 1024 / 1024)
        bps >= 1024 -> "%.0f KB/s".format(bps / 1024)
        else -> "0 KB/s"
    }
}

suspend fun failureDiag(app: AppState): String {
    val d = runCatching { app.call("player.opts") }.getOrNull().obj()
        ?: return "播放器没给出原因(诊断也没读到)。"
    val vo = d.str("current-vo").orEmpty().ifBlank { d.str("vo").orEmpty() }
    val w = d.str("dwidth")?.toIntOrNull() ?: 0
    val h = d.str("dheight")?.toIntOrNull() ?: 0
    val head = when {
        vo.isBlank() -> "视频输出没能建起来(vo 是空的)"
        w <= 0 || h <= 0 -> "视频输出建起来了,但一帧都没解出来"
        else -> "画面有 " + w + "×" + h + ",但没能上屏"
    }
    val tail = listOfNotNull(
        vo.takeIf { it.isNotBlank() }?.let { "vo=" + it },
        d.str("hwdec-current")?.takeIf { it.isNotBlank() }?.let { "解码=" + it },
        d.str("video-codec")?.takeIf { it.isNotBlank() },
        d.str("last_error")?.takeIf { it.isNotBlank() },
    ).joinToString(" · ")
    return if (tail.isEmpty()) head else head + "\n" + tail
}

suspend fun loadExternalAss(app: AppState, subs: JsonElement?) = withContext(Dispatchers.IO) {
    if (!Libass.available) return@withContext
    val list = subs.arr().mapNotNull { it.obj() }
    val ordered = list.sortedByDescending { it.bool("is_default") }
    for (o in ordered) {
        val u = o.str("url")?.takeIf { it.isNotBlank() } ?: continue
        val bytes = runCatching {
            val c = URL(u).openConnection() as HttpURLConnection
            c.connectTimeout = 8000
            c.readTimeout = 15000
            c.setRequestProperty("User-Agent", "LinPlayer/" + BuildConfig.VERSION_NAME)
            c.inputStream.use { st -> st.readBytes() }
        }.getOrNull() ?: continue
        if (bytes.isEmpty() || bytes.size > (4 shl 20)) continue
        val head = String(bytes, 0, minOf(bytes.size, 512), Charsets.UTF_8)
        if (!head.contains("[Script Info]") && !head.contains("[V4+ Styles]") &&
            !head.contains("[V4 Styles]")
        ) continue
        if (Libass.activateFile(u, bytes, LIBASS_FONTS_DIR)) return@withContext
    }
}

suspend fun loadEmbeddedFonts(url: String) = withContext(Dispatchers.IO) {
    if (!Libass.available) return@withContext
    val ua = "LinPlayer/" + BuildConfig.VERSION_NAME
    val fonts = runCatching { MkvFonts.extract(MkvFonts.ranged(url, ua)) }.getOrDefault(emptyList())
    if (fonts.isNotEmpty()) Libass.addFonts(fonts)
}

@OptIn(UnstableApi::class)
fun exoTracks(exo: ExoPlayer, kind: String): List<Triple<String, String?, String>> {
    val want = if (kind == "audio") C.TRACK_TYPE_AUDIO else C.TRACK_TYPE_TEXT
    val out = ArrayList<Triple<String, String?, String>>()
    if (want == C.TRACK_TYPE_TEXT) out.add(Triple(EXO_TRACK_OFF, null, "关闭字幕"))
    exo.currentTracks.groups.forEachIndexed { gi, g ->
        if (g.type != want) return@forEachIndexed
        for (ti in 0 until g.length) {
            val f = g.getTrackFormat(ti)
            val name = listOfNotNull(
                f.label,
                f.language,
                if (Libass.isAss(f)) "特效" else null,
            ).joinToString(" · ").ifBlank { "轨道 ${gi + 1}-${ti + 1}" }
            out.add(Triple("$gi:$ti", f.language, name))
        }
    }
    return out
}

@OptIn(UnstableApi::class)
fun exoCurrent(exo: ExoPlayer, kind: String): String? {
    val want = if (kind == "audio") C.TRACK_TYPE_AUDIO else C.TRACK_TYPE_TEXT
    exo.currentTracks.groups.forEachIndexed { gi, g ->
        if (g.type != want) return@forEachIndexed
        for (ti in 0 until g.length) if (g.isTrackSelected(ti)) return "$gi:$ti"
    }
    return if (want == C.TRACK_TYPE_TEXT) EXO_TRACK_OFF else null
}

@OptIn(UnstableApi::class)
fun exoPick(exo: ExoPlayer, kind: String, id: String) {
    val text = C.TRACK_TYPE_TEXT
    if (id == EXO_TRACK_OFF) {
        Libass.deactivate()
        exo.trackSelectionParameters = exo.trackSelectionParameters.buildUpon()
            .clearOverridesOfType(text)
            .setTrackTypeDisabled(text, true)
            .build()
        return
    }
    val gi = id.substringBefore(':').toIntOrNull() ?: return
    val ti = id.substringAfter(':').toIntOrNull() ?: return
    val g = exo.currentTracks.groups.getOrNull(gi) ?: return
    if (ti !in 0 until g.length) return
    val type = g.type
    exo.trackSelectionParameters = exo.trackSelectionParameters.buildUpon()
        .setTrackTypeDisabled(type, false)
        .setOverrideForType(TrackSelectionOverride(g.mediaTrackGroup, ti))
        .build()
    if (type == text && !Libass.isAss(g.getTrackFormat(ti))) Libass.deactivate()
}
