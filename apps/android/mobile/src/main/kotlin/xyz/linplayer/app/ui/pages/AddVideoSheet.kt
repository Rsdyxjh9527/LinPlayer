package xyz.linplayer.app.ui.pages

import android.content.ClipboardManager
import android.content.Context
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import xyz.linplayer.app.core.CoreException
import xyz.linplayer.app.data.LocalApp
import xyz.linplayer.app.data.ToastKind
import xyz.linplayer.app.data.arr
import xyz.linplayer.app.data.dbl
import xyz.linplayer.app.data.obj
import xyz.linplayer.app.data.str
import xyz.linplayer.app.ui.components.BtnKind
import xyz.linplayer.app.ui.components.Dim2
import xyz.linplayer.app.ui.components.LpButton
import xyz.linplayer.app.ui.components.LpField
import xyz.linplayer.app.ui.components.LpPill
import xyz.linplayer.app.ui.components.LpSheet
import xyz.linplayer.app.ui.theme.Lp
import xyz.linplayer.app.ui.theme.LpIcons
import xyz.linplayer.app.ui.theme.Sp

/**
 * 新增视频:粘贴磁力链接(提交 115 离线下载)或 115 分享链接(转存),
 * 服务器下载/转存后自动刮削入库。提交后每 5 秒轮询一次进度,最多约 10 分钟;
 * 关掉弹窗即停轮询(LaunchedEffect 随组合销毁取消),任务本身在服务器继续跑。
 */

private enum class AddPhase { Edit, Working, Done, Failed }

private data class DetectedLink(val kind: String, val link: String) // kind: magnet / ed2k / share

private val magnetInText = Regex("""magnet:\?[^\s"'<>，。；]+""", RegexOption.IGNORE_CASE)
private val magnetHash = Regex("""xt=urn:btih:[a-z0-9]{32,40}""", RegexOption.IGNORE_CASE)
private val share115InText = Regex(
    """(?:https?://)?(?:www\.)?(?:(?:115\.com|115cdn\.com|anxia\.com)/s/|share\.115\.com/)[A-Za-z0-9_-]+(?:\?[^\s"'<>，。；]*)?""",
    RegexOption.IGNORE_CASE,
)
private val ed2kInText = Regex(
    """ed2k://\|file\|[^|\s]+\|\d+\|[a-fA-F0-9]{32}\|(?:/[^\s"'<>，。；]*)?""",
    RegexOption.IGNORE_CASE,
)
private val extractCode = Regex("""(?:提取码|访问码|密码)[:：\s]*([A-Za-z0-9]{4,8})""")

/** 从粘贴的整段文字里抠出链接(分享文案常带标题和提取码),识别不了返回 null。 */
private fun detectLink(text: String): DetectedLink? {
    magnetInText.find(text)?.value?.trimEnd('.', ',', ')', ']', '。')?.let { m ->
        if (magnetHash.containsMatchIn(m)) return DetectedLink("magnet", m)
    }
    ed2kInText.find(text)?.value?.let { return DetectedLink("ed2k", it) }
    share115InText.find(text)?.value?.trimEnd('.', ',', ')', ']', '。')?.let { s ->
        var link = if (s.contains("://")) s else "https://$s"
        if (!link.contains("password=", ignoreCase = true)) {
            extractCode.find(text)?.groupValues?.getOrNull(1)?.let { code ->
                link += (if (link.contains('?')) "&" else "?") + "password=" + code
            }
        }
        return DetectedLink("share", link)
    }
    return null
}

private fun readClipboard(ctx: Context): String = runCatching {
    val cm = ctx.getSystemService(ClipboardManager::class.java) ?: return@runCatching ""
    val item = cm.primaryClip?.takeIf { it.itemCount > 0 }?.getItemAt(0) ?: return@runCatching ""
    item.coerceToText(ctx)?.toString().orEmpty()
}.getOrDefault("")

@Composable
fun AddVideoSheet(onDismiss: () -> Unit) {
    val app = LocalApp.current
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()
    val c = Lp.colors

    var text by remember { mutableStateOf("") }
    var phase by remember { mutableStateOf(AddPhase.Edit) }
    var submitting by remember { mutableStateOf(false) }
    var job by remember { mutableStateOf<String?>(null) }
    var statusLine by remember { mutableStateOf("") }
    var errorLine by remember { mutableStateOf<String?>(null) }

    val detected = remember(text) { detectLink(text) }
    var folders by remember { mutableStateOf(listOf("/日产系", "/日产系/精品4K")) }
    var savePath by remember { mutableStateOf("/日产系") }
    LaunchedEffect(Unit) {
        runCatching { app.call("library.addFolders", args()) }.getOrNull()?.obj()
            ?.get("folders").arr().mapNotNull { it.obj()?.str("path") }
            .takeIf { it.isNotEmpty() }?.let { folders = it }
    }

    // 轮询进度:5 秒一次、上限 120 次(约 10 分钟);弹窗关闭即取消。
    LaunchedEffect(job) {
        val j = job ?: return@LaunchedEffect
        var misses = 0
        repeat(120) {
            delay(5_000)
            val res = runCatching { app.call("library.addVideoStatus", args("job" to j)) }
                .getOrNull()?.obj()
            if (res == null) {
                // 偶发查不到不判失败,继续轮询;连着查不到才提示一句。
                if (++misses >= 3) statusLine = "暂时查不到进度,还在重试…(任务在服务器继续处理)"
                return@repeat
            }
            misses = 0
            val msg = res.str("message").orEmpty()
            when (res.str("status")) {
                "downloading" -> {
                    val p = res.dbl("progress")
                    val pct = p?.let { " ${if (it <= 1.0) (it * 100).toInt() else it.toInt()}%" }.orEmpty()
                    statusLine = "下载中$pct" + if (msg.isNotBlank()) " · $msg" else ""
                }
                "ingesting" -> statusLine = "入库中(刮削整理)" + if (msg.isNotBlank()) " · $msg" else ""
                "done" -> {
                    phase = AddPhase.Done
                    statusLine = (if (msg.isNotBlank()) "$msg。" else "") + "已入库,刷新首页即可看到。"
                    app.toast("新增视频已入库,刷新首页即可看到", ToastKind.Ok)
                    return@LaunchedEffect
                }
                "failed" -> {
                    phase = AddPhase.Failed
                    statusLine = if (msg.isNotBlank()) msg else "处理失败,请换个链接重试"
                    return@LaunchedEffect
                }
                else -> if (msg.isNotBlank()) statusLine = msg
            }
        }
        if (phase == AddPhase.Working) {
            statusLine = "还在处理中(已等约 10 分钟),可先关闭,稍后刷新首页查看是否入库。"
        }
    }

    LpSheet(onDismiss = onDismiss, title = "新增视频") {
        Column {
            when (phase) {
                AddPhase.Edit -> {
                    LpField(
                        value = text,
                        onChange = { text = it; errorLine = null },
                        placeholder = "粘贴磁力、ed2k 链接或 115 分享链接",
                        lines = 3,
                    )
                    Spacer(Modifier.height(Sp.x10))
                    Row(Modifier.fillMaxWidth()) {
                        LpPill(
                            text = "从剪贴板粘贴",
                            selected = false,
                            onClick = {
                                val pasted = readClipboard(ctx).trim()
                                if (pasted.isEmpty()) {
                                    app.toast("剪贴板里没有文字", ToastKind.Info)
                                } else {
                                    text = pasted
                                    errorLine = null
                                }
                            },
                        )
                    }
                    Spacer(Modifier.height(Sp.x10))
                    Dim2("保存到")
                    Spacer(Modifier.height(Sp.x8))
                    Row(
                        Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                    ) {
                        folders.forEach { f ->
                            LpPill(
                                text = if (f == "/日产系") "日产系根目录" else f.removePrefix("/日产系/"),
                                selected = savePath == f,
                                onClick = { savePath = f },
                            )
                            Spacer(Modifier.width(Sp.x8))
                        }
                    }
                    Spacer(Modifier.height(Sp.x10))
                    Dim2(
                        when {
                            detected?.kind == "magnet" -> "已识别:磁力链接,将提交 115 离线下载,完成后自动刮削入库。"
                            detected?.kind == "ed2k" -> "已识别:ed2k 链接,将提交 115 离线下载,完成后自动刮削入库。"
                            detected?.kind == "share" -> "已识别:115 分享链接,将转存到网盘并自动刮削入库。"
                            text.isBlank() -> "支持磁力、ed2k 链接与 115 分享链接(可整段粘贴分享文案)。"
                            else -> "无法识别,请粘贴磁力、ed2k 链接或 115 分享链接。"
                        },
                    )
                    if (errorLine != null) {
                        Spacer(Modifier.height(Sp.x8))
                        Text(errorLine.orEmpty(), color = c.bad, fontSize = 13.sp)
                    }
                    Spacer(Modifier.height(Sp.x16))
                    LpButton(
                        text = if (submitting) "提交中…" else "提交",
                        onClick = {
                            val d = detected ?: return@LpButton
                            if (submitting) return@LpButton
                            submitting = true
                            errorLine = null
                            scope.launch {
                                runCatching {
                                    app.call("library.addVideo", args("link" to d.link, "path" to savePath))
                                }.onSuccess { res ->
                                    submitting = false
                                    val o = res.obj()
                                    val msg = o.str("message").orEmpty()
                                    statusLine = when (o.str("status")) {
                                        "submitted" -> "已提交离线下载" + if (msg.isNotBlank()) " · $msg" else ""
                                        "saved" -> "已转存,等待入库" + if (msg.isNotBlank()) " · $msg" else ""
                                        else -> msg.ifBlank { "已提交,处理中…" }
                                    }
                                    val j = o.str("job").orEmpty()
                                    if (j.isBlank()) {
                                        phase = AddPhase.Done
                                        statusLine += "。刷新首页即可看到。"
                                    } else {
                                        phase = AddPhase.Working
                                        job = j
                                    }
                                }.onFailure {
                                    submitting = false
                                    // 含「此构建未注入新增令牌,新增功能不可用」等核心层原话
                                    errorLine = (it as? CoreException)?.message ?: it.message ?: "提交失败"
                                }
                            }
                        },
                        m = Modifier.fillMaxWidth(),
                        enabled = detected != null && !submitting,
                        loading = submitting,
                        icon = LpIcons.download,
                    )
                }

                AddPhase.Working, AddPhase.Done, AddPhase.Failed -> {
                    Dim2(statusLine.ifBlank { "处理中…" })
                    if (phase == AddPhase.Working) {
                        Spacer(Modifier.height(Sp.x8))
                        Dim2("可以关掉这个弹窗,任务会在服务器继续处理;入库后刷新首页即可看到。")
                    }
                    Spacer(Modifier.height(Sp.x16))
                    Row(Modifier.fillMaxWidth()) {
                        if (phase == AddPhase.Failed) {
                            LpButton(
                                text = "换个链接重试",
                                onClick = {
                                    phase = AddPhase.Edit
                                    job = null
                                    statusLine = ""
                                },
                                m = Modifier.weight(1f),
                                kind = BtnKind.Secondary,
                            )
                            Spacer(Modifier.width(Sp.x10))
                        }
                        LpButton(
                            text = "关闭",
                            onClick = onDismiss,
                            m = Modifier.weight(1f),
                        )
                    }
                }
            }
            Spacer(Modifier.height(Sp.x8))
        }
    }
}
