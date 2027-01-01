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
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.launch
import xyz.linplayer.app.core.CoreException
import xyz.linplayer.app.data.LocalApp
import xyz.linplayer.app.data.ToastKind
import xyz.linplayer.app.data.arr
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
 * 新增视频弹窗,两个页签可点击切换:「新增视频」粘贴磁力/ed2k/115 分享链接提交;
 * 「入库」看任务详情(阶段/进度/保存路径/完成失败),不再靠弹窗堆状态。
 * 进度状态与轮询在 AddVideoTask(全局),关掉弹窗后顶部横幅继续显示进度,
 * 点横幅重开本弹窗并定位到入库页;提交成功自动切到入库页。
 */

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
    var submitting by remember { mutableStateOf(false) }
    var errorLine by remember { mutableStateOf<String?>(null) }
    // 无 job 直接完成的提交(极少数)用本地完成行;有 job 的走全局任务状态
    var localDoneLine by remember { mutableStateOf<String?>(null) }
    val task by AddVideoTask.state.collectAsStateWithLifecycle()
    val tab by AddVideoTask.sheetTab.collectAsStateWithLifecycle()

    val detected = remember(text) { detectLink(text) }
    var folders by remember { mutableStateOf(listOf("/日产系", "/日产系/精品4K")) }
    var savePath by remember { mutableStateOf("/日产系") }
    LaunchedEffect(Unit) {
        runCatching { app.call("library.addFolders", args()) }.getOrNull()?.obj()
            ?.get("folders").arr().mapNotNull { it.obj()?.str("path") }
            .takeIf { it.isNotEmpty() }?.let { folders = it }
    }

    LpSheet(onDismiss = onDismiss, title = null) {
        Column {
            Row(Modifier.fillMaxWidth()) {
                LpPill(
                    text = "新增视频",
                    selected = tab == AddSheetTab.Add,
                    onClick = { AddVideoTask.selectTab(AddSheetTab.Add) },
                )
                Spacer(Modifier.width(Sp.x8))
                LpPill(
                    text = when (task?.phase) {
                        AddTaskPhase.Working -> "入库中"
                        AddTaskPhase.Done -> "入库完成"
                        AddTaskPhase.Failed -> "入库失败"
                        null -> "入库"
                    },
                    selected = tab == AddSheetTab.Ingest,
                    onClick = { AddVideoTask.selectTab(AddSheetTab.Ingest) },
                )
            }
            Spacer(Modifier.height(Sp.x16))
            when (tab) {
                AddSheetTab.Add -> {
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
                            val path = savePath
                            scope.launch {
                                runCatching {
                                    app.call("library.addVideo", args("link" to d.link, "path" to path))
                                }.onSuccess { res ->
                                    submitting = false
                                    val o = res.obj()
                                    val msg = o.str("message").orEmpty()
                                    val line = when (o.str("status")) {
                                        "submitted" -> "已提交离线下载" + if (msg.isNotBlank()) " · $msg" else ""
                                        "saved" -> "已转存,等待入库" + if (msg.isNotBlank()) " · $msg" else ""
                                        else -> msg.ifBlank { "已提交,处理中…" }
                                    }
                                    val j = o.str("job").orEmpty()
                                    if (j.isBlank()) {
                                        localDoneLine = "$line。刷新首页即可看到。"
                                    } else {
                                        localDoneLine = null
                                        AddVideoTask.start(app, j, line, path)
                                    }
                                    text = ""
                                    AddVideoTask.selectTab(AddSheetTab.Ingest)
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

                AddSheetTab.Ingest -> {
                    val t = task
                    if (t == null && localDoneLine == null) {
                        Dim2("暂无入库任务。在「新增视频」页提交链接后,这里显示入库进度。")
                        Spacer(Modifier.height(Sp.x16))
                        LpButton(
                            text = "去新增视频",
                            onClick = { AddVideoTask.selectTab(AddSheetTab.Add) },
                            m = Modifier.fillMaxWidth(),
                        )
                    } else {
                        Text(
                            when (t?.phase) {
                                AddTaskPhase.Working -> "入库中"
                                AddTaskPhase.Done -> "入库完成"
                                AddTaskPhase.Failed -> "入库失败"
                                null -> "入库完成"
                            },
                            color = if (t?.phase == AddTaskPhase.Failed) c.bad else c.fg,
                            fontSize = 16.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                        Spacer(Modifier.height(Sp.x8))
                        Dim2(t?.statusLine ?: localDoneLine ?: "处理中…")
                        if (t != null && t.phase == AddTaskPhase.Working) {
                            Spacer(Modifier.height(Sp.x12))
                            val p = t.progress
                            if (p != null) {
                                LinearProgressIndicator(
                                    progress = { p },
                                    modifier = Modifier.fillMaxWidth().height(4.dp)
                                        .clip(RoundedCornerShape(2.dp)),
                                    color = c.gold,
                                    trackColor = c.s3,
                                )
                            } else {
                                LinearProgressIndicator(
                                    modifier = Modifier.fillMaxWidth().height(4.dp)
                                        .clip(RoundedCornerShape(2.dp)),
                                    color = c.gold,
                                    trackColor = c.s3,
                                )
                            }
                            Spacer(Modifier.height(Sp.x8))
                            Dim2("可以关掉这个弹窗,任务会在服务器继续处理;入库后刷新首页即可看到。")
                        }
                        val shownPath = t?.savePath?.takeIf { it.isNotBlank() } ?: savePath
                        Spacer(Modifier.height(Sp.x12))
                        Dim2("保存到:115$shownPath")
                        Spacer(Modifier.height(Sp.x16))
                        Row(Modifier.fillMaxWidth()) {
                            if (t?.phase == AddTaskPhase.Failed) {
                                LpButton(
                                    text = "换个链接重试",
                                    onClick = {
                                        AddVideoTask.clear()
                                        localDoneLine = null
                                        AddVideoTask.selectTab(AddSheetTab.Add)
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
            }
            Spacer(Modifier.height(Sp.x8))
        }
    }
}
