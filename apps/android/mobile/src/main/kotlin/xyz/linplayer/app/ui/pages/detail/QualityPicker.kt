package xyz.linplayer.app.ui.pages

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import xyz.linplayer.app.data.LocalApp
import xyz.linplayer.app.data.arr
import xyz.linplayer.app.data.dbl
import xyz.linplayer.app.data.obj
import xyz.linplayer.app.data.str
import xyz.linplayer.app.ui.components.Dim2
import xyz.linplayer.app.ui.components.Dim3
import xyz.linplayer.app.ui.components.LpDialog
import xyz.linplayer.app.ui.components.OptRow
import xyz.linplayer.app.ui.player.extractJavCode
import xyz.linplayer.app.ui.theme.Dim
import xyz.linplayer.app.ui.theme.Lp
import xyz.linplayer.app.ui.theme.LpRadius

/**
 * 选择画质:同一番号在 Emby 里可能有多份条目(普通分类库一份、115「精品4K」
 * 文件夹入库后在「精品4K」库又一份),全库按番号搜出来逐个标画质,点选直达播放。
 *
 * 画质判定顺序:路径/库名含 4K → 4K;否则看媒体流高度(>=2160 为 4K、
 * >=1080 为 1080P、>=720 为 720P,其余标实际高度)。STRM 的媒体流信息
 * Emby 探测是桩数据,精品4K 靠路径段识别最可靠,所以路径优先。
 */
internal data class QualityOption(
    val id: String,
    val name: String,
    val path: String?,
    val runtimeSecs: Double,
    val resumeSecs: Double,
    val sizeBytes: Long?,
    val width: Long?,
    val height: Long?,
    val current: Boolean,
) {
    val quality: String get() = qualityLabel(path, name, height)
    val library: String? get() = libraryLabel(path)
    val is4k: Boolean get() = quality == "4K"
}

internal fun qualityLabel(path: String?, name: String, height: Long?): String {
    val hay = ((path ?: "") + " " + name).lowercase()
    if (hay.contains("4k") || hay.contains("2160p") || hay.contains("uhd")) return "4K"
    val h = height ?: return "未知画质"
    return when {
        h >= 2000 -> "4K"
        h >= 1000 -> "1080P"
        h >= 700 -> "720P"
        h > 0 -> "${h}P"
        else -> "未知画质"
    }
}

/** 从条目路径认所在库:优先「精品4K」段,其次「日产系」下一段,再退到父文件夹名。 */
internal fun libraryLabel(path: String?): String? {
    val segs = path?.split('/', '\\')?.filter { it.isNotBlank() } ?: return null
    segs.firstOrNull { it.contains("4K", ignoreCase = true) }?.let { return it }
    val idx = segs.indexOf("日产系")
    if (idx >= 0 && idx + 1 < segs.size - 1) return segs[idx + 1]
    return segs.getOrNull(segs.size - 2)
}

@Composable
internal fun QualityPickerDialog(
    currentItemId: String,
    currentTitle: String,
    currentResumeSecs: Double,
    onClose: () -> Unit,
    onPlay: (itemId: String, title: String, resumeSecs: Double) -> Unit,
) {
    val app = LocalApp.current
    var loading by remember { mutableStateOf(true) }
    var options by remember { mutableStateOf<List<QualityOption>>(emptyList()) }
    val code = remember(currentTitle) { extractJavCode(currentTitle) }

    LaunchedEffect(currentItemId, code) {
        loading = true
        val found = if (code == null) {
            emptyList()
        } else {
            runCatching {
                app.call(
                    "emby.search",
                    args("query" to code, "types" to jsonArrayOf(listOf("Movie")), "limit" to 50),
                ).arr().mapNotNull { it.obj() }
                    .filter { extractJavCode(it.str("name") ?: "") == code }
            }.getOrDefault(emptyList())
        }
        // 当前条目不在搜索结果里(标题无番号/搜索漏掉)也要列出来打勾
        val rows = found.ifEmpty {
            listOf(
                kotlinx.serialization.json.JsonObject(
                    mapOf(
                        "id" to kotlinx.serialization.json.JsonPrimitive(currentItemId),
                        "name" to kotlinx.serialization.json.JsonPrimitive(currentTitle),
                        "runtime_secs" to kotlinx.serialization.json.JsonPrimitive(0.0),
                        "resume_secs" to kotlinx.serialization.json.JsonPrimitive(currentResumeSecs),
                    ),
                ),
            )
        }
        options = coroutineScope {
            rows.map { o ->
                async {
                    val id = o.str("id") ?: return@async null
                    val ver = runCatching {
                        Version.list(app.call("emby.itemMedia", args("item_id" to id)))
                    }.getOrDefault(emptyList())
                        .let { vs -> defaultVersion(vs) ?: vs.firstOrNull() }
                    val video = ver?.of("Video")?.firstOrNull()
                    QualityOption(
                        id = id,
                        name = o.str("name") ?: currentTitle,
                        path = o.str("path"),
                        runtimeSecs = o.dbl("runtime_secs") ?: 0.0,
                        resumeSecs = o.dbl("resume_secs") ?: 0.0,
                        sizeBytes = ver?.sizeBytes,
                        width = video?.width,
                        height = video?.height,
                        current = id == currentItemId,
                    )
                }
            }.awaitAll().filterNotNull()
        }.sortedWith(
            compareByDescending<QualityOption> { it.is4k }
                .thenByDescending { it.height ?: 0L }
                .thenByDescending { it.sizeBytes ?: 0L },
        )
        loading = false
    }

    LpDialog(onClose, "选择画质") {
        Column {
            when {
                loading -> Dim3("查找同番号画质…")
                options.size <= 1 -> Dim2("暂无其他画质，只有当前这一份。把 4K 版放进 115「精品4K」文件夹入库后，这里就能切换。")
            }
            val listShape = RoundedCornerShape(LpRadius.card)
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(listShape)
                    .background(Lp.colors.s2)
                    .border(Dim.hairline, Lp.colors.line, listShape),
            ) {
                LazyColumn(Modifier.fillMaxWidth().heightIn(max = 360.dp)) {
                    items(options, key = { it.id }) { o ->
                        val sub = listOfNotNull(
                            o.library,
                            if (o.width != null && o.height != null) "${o.width}×${o.height}" else null,
                            fmtSize(o.sizeBytes),
                            o.runtimeSecs.takeIf { it > 0 }?.let { fmtDur(it) },
                        ).joinToString(" · ").takeIf { it.isNotEmpty() }
                        OptRow(
                            label = o.quality,
                            onClick = {
                                onClose()
                                if (!o.current) {
                                    // 续播位置取两份里更靠后的,切画质不丢进度;
                                    // 字幕记忆按番号共享,进播放页自动挂
                                    onPlay(o.id, o.name, maxOf(currentResumeSecs, o.resumeSecs))
                                }
                            },
                            sub = sub,
                            selected = o.current,
                            badge = if (o.current) "当前" else null,
                        )
                    }
                }
            }
        }
    }
}
