package xyz.linplayer.app.ui.player

import androidx.compose.runtime.mutableStateOf
import java.nio.ByteBuffer
import java.nio.charset.Charset
import java.nio.charset.CodingErrorAction

/**
 * ExoPlayer 外挂 SRT/VTT 自解析渲染。
 *
 * 旧路把字幕塞进 MediaItem 再 prepare(),115 缓冲全丢、转圈数秒。
 * 这里解析成 cue 列表,由 ExoSubtitles 按播放位置直接画,不碰媒体流。
 */
object ExternalCues {
    data class Cue(val startMs: Long, val endMs: Long, val text: String)

    val cues = mutableStateOf<List<Cue>>(emptyList())
    val title = mutableStateOf("")

    fun activate(label: String, bytes: ByteArray): Boolean {
        val parsed = parse(decode(bytes))
        if (parsed.isEmpty()) return false
        title.value = label
        cues.value = parsed
        return true
    }

    fun deactivate() {
        cues.value = emptyList()
        title.value = ""
    }

    fun textAt(posMs: Long): String? =
        cues.value.firstOrNull { posMs in it.startMs until it.endMs }?.text

    internal fun decode(bytes: ByteArray): String {
        val body = if (bytes.size >= 3 && bytes[0] == 0xEF.toByte()) bytes.copyOfRange(3, bytes.size) else bytes
        return runCatching {
            Charsets.UTF_8.newDecoder()
                .onMalformedInput(CodingErrorAction.REPORT)
                .decode(ByteBuffer.wrap(body)).toString()
        }.getOrElse { String(body, Charset.forName("GBK")) }
    }

    internal fun parse(content: String): List<Cue> {
        val out = mutableListOf<Cue>()
        val timeRe = Regex("""(\d{1,2}):(\d{2}):(\d{2})[,.](\d{1,3})\s*-->\s*(\d{1,2}):(\d{2}):(\d{2})[,.](\d{1,3})""")
        val blocks = content.replace("\r\n", "\n").split(Regex("\n\\s*\n"))
        for (block in blocks) {
            val lines = block.lines().map { it.trim() }.filter { it.isNotEmpty() }
            val ti = lines.indexOfFirst { timeRe.containsMatchIn(it) }
            if (ti < 0) continue
            val m = timeRe.find(lines[ti]) ?: continue
            fun ms(g: Int): Long {
                val h = m.groupValues[g].toLong()
                val min = m.groupValues[g + 1].toLong()
                val sec = m.groupValues[g + 2].toLong()
                val frac = m.groupValues[g + 3].padEnd(3, '0').toLong()
                return ((h * 60 + min) * 60 + sec) * 1000 + frac
            }
            val text = lines.drop(ti + 1).joinToString("\n")
                .replace(Regex("<[^>]+>"), "")
                .replace(Regex("\\{\\\\[^}]+}"), "")
                .trim()
            if (text.isNotEmpty()) out += Cue(ms(1), ms(5), text)
        }
        return out.sortedBy { it.startMs }
    }
}
