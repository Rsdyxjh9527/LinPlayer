package xyz.linplayer.app.tv

import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Column
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.key
import androidx.compose.ui.platform.LocalContext
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import xyz.linplayer.app.data.LocalApp
import xyz.linplayer.app.data.ToastKind
import xyz.linplayer.app.data.UiPrefs
import xyz.linplayer.app.data.bool
import xyz.linplayer.app.data.dbl
import xyz.linplayer.app.data.obj
import xyz.linplayer.app.data.str
import xyz.linplayer.app.ui.pages.ArnetLevelItem
import xyz.linplayer.app.ui.pages.ArnetStateSnapshot
import xyz.linplayer.app.ui.pages.applyProgress
import xyz.linplayer.app.ui.pages.arnetStatusLabel
import xyz.linplayer.app.ui.pages.formatArnetBytes
import xyz.linplayer.app.ui.pages.parseArnetProgress
import xyz.linplayer.app.ui.pages.parseArnetState
import xyz.linplayer.app.tv.kit.PanelItem
import xyz.linplayer.app.ui.pages.args
import xyz.linplayer.app.ui.player.SubStyle

/** 语言 17 项【继承旧 TV】。核心层收 Emby 的三字母码;「自动」传 **null**,不许传空串。 */
private val Langs = listOf(
    "自动" to null, "中文" to "chi", "粤语" to "yue", "日语" to "jpn", "英语" to "eng", "韩语" to "kor", "法语" to "fre",
    "德语" to "ger", "西班牙语" to "spa", "葡萄牙语" to "por", "意大利语" to "ita", "俄语" to "rus", "泰语" to "tha",
    "越南语" to "vie", "印尼语" to "ind", "阿拉伯语" to "ara", "印地语" to "hin",
)

// ---------------------------------------------------------------- 播放

@Composable
internal fun PlaybackGroup(overlay: Overlay) {
    val app = LocalApp.current
    val ctx = LocalContext.current
    val scope = rememberCoroutineScope()
    var prefs by remember { mutableStateOf<JsonObject?>(null) }
    LaunchedEffect(Unit) {
        prefs = runCatching { app.call("player.getPlaybackPrefs") }.getOrNull().obj()
    }
    suspend fun send(key: String, v: Any) {
        prefs = app.call("player.setPlaybackPrefs", args(key to v)).obj()?.let { p ->
            JsonObject((prefs ?: JsonObject(emptyMap())) + (key to (p[key] ?: JsonPrimitive(v.toString()))))
        } ?: prefs
    }
    fun flip(key: String, on: Boolean, value: (Boolean) -> Any = { it }) {
        val old = prefs
        prefs = JsonObject((prefs ?: JsonObject(emptyMap())) + (key to JsonPrimitive(value(!on).toString()).let {
            if (value(!on) is Boolean) JsonPrimitive(!on) else it
        }))
        scope.launch { runCatching { app.call("player.setPlaybackPrefs", args(key to value(!on))) }.onFailure { prefs = old; app.report(it) } }
    }
    val p = prefs
    Column {
        if (p == null) { SkelRows(6); return@Column }
        Group("解码")
        val hw = p.str("hwdec") != "no"
        PanelItem("硬件解码", sub = "关掉后走软解,弱一点的盒子会卡", switch = hw, modifier = Modifier.memo("set.hwdec"),
            onClick = { flip("hwdec", hw) { if (it) "auto-safe" else "no" } })
        val dv = p.bool("dolby_auto_sw")
        PanelItem("杜比视界自动软解", switch = dv, modifier = Modifier.memo("set.dv"), onClick = { flip("dolby_auto_sw", dv) })
        Group("播放")
        val speed = p.dbl("default_speed") ?: 1.0
        PanelItem("默认倍速", value = "${speed}x", chevron = true, modifier = Modifier.memo("set.speed"), onClick = {
            overlay.pick("默认倍速", listOf(0.5, 0.75, 1.0, 1.25, 1.5, 2.0, 3.0).map { "${it}x" to it }, speed) { v ->
                scope.launch { runCatching { send("default_speed", v) }.onFailure { app.report(it) } }
            }
        })
        PanelItem("默认播放内核", value = if (UiPrefs.engine.value == "exo") "ExoPlayer" else "mpv", chevron = true, modifier = Modifier.memo("set.engine"), onClick = {
            overlay.pick("默认播放内核", listOf("mpv" to "mpv", "ExoPlayer" to "exo"), UiPrefs.engine.value) { UiPrefs.setEngine(ctx, it) }
        })
        val steps = listOf(5, 10, 15, 30)
        PanelItem("快进步长", value = "${UiPrefs.tvSeekStep.value} 秒", step = true, modifier = Modifier.memo("set.step"), onStep = { d ->
            val i = (steps.indexOf(UiPrefs.tvSeekStep.value).coerceAtLeast(0) + d).coerceIn(0, steps.lastIndex)
            UiPrefs.setTv(ctx, "tv_seek_step", steps[i])
        })
        PanelItem("长按倍速", value = "${UiPrefs.tvHoldSpeed.value}x", chevron = true, modifier = Modifier.memo("set.hold"), onClick = {
            overlay.pick("长按倍速", listOf(2.0, 3.0, 4.0).map { "${it}x" to it }, UiPrefs.tvHoldSpeed.value) { UiPrefs.setTv(ctx, "tv_hold_speed", it) }
        })
        PanelItem("自动播放下一集", sub = "关掉之后播完只出下一集卡,不倒计时", switch = UiPrefs.tvAutoNext.value, modifier = Modifier.memo("set.autonext"),
            onClick = { UiPrefs.setTv(ctx, "tv_auto_next", !UiPrefs.tvAutoNext.value) })
        ArnetSettingsGroup(overlay)
    }
}

@Composable
private fun ArnetSettingsGroup(overlay: Overlay) {
    val app = LocalApp.current
    val scope = rememberCoroutineScope()
    var state by remember { mutableStateOf<ArnetStateSnapshot?>(null) }
    var advancedExpanded by remember { mutableStateOf(false) }

    suspend fun reload() {
        val raw = runCatching { app.call("player.arnetState") }.getOrNull().obj()
        parseArnetState(raw)?.let { state = it }
    }

    LaunchedEffect(Unit) {
        reload()
    }

    LaunchedEffect(Unit) {
        app.core.events.collect { ev ->
            if (ev.name != "player.arnetProgress") return@collect
            val progress = parseArnetProgress(ev.data.obj()) ?: return@collect
            state = state?.applyProgress(progress)
            when (progress.stage) {
                "ready" -> {
                    val label = state?.levels?.firstOrNull { it.id == progress.level }?.name ?: progress.level
                    app.toast("$label 已就绪", ToastKind.Ok)
                    reload()
                }
                "failed" -> {
                    if (progress.message.isNotBlank()) app.toast(progress.message, ToastKind.Error)
                    reload()
                }
            }
        }
    }

    val snap = state ?: return
    if (snap.levels.isEmpty()) return

    fun prepare(levelId: String) {
        scope.launch {
            runCatching { app.call("player.arnetPrepare", args("level" to levelId)) }
                .onSuccess {
                    state = state?.copy(
                        busy = true,
                        levels = state?.levels.orEmpty().map {
                            if (it.id == levelId && !it.isReady) {
                                it.copy(status = "downloading", error = "", progressMessage = "准备下载…")
                            } else it
                        },
                    )
                }
                .onFailure { app.report(it) }
        }
    }

    fun selectLevel(levelId: String) {
        scope.launch {
            runCatching {
                val r = app.call("player.setShaderLevel", args("level" to levelId)).obj()
                if (r.bool("reverted")) app.toast(r.str("note") ?: "这档在这台机器上跑不起来", ToastKind.Error)
                else app.toast(if (levelId == "off") "已关闭默认超分" else "已设为默认超分", ToastKind.Ok)
            }.onFailure { app.report(it) }
            reload()
        }
    }

    fun removeLevel(levelId: String) {
        scope.launch {
            runCatching { app.call("player.arnetRemove", args("level" to levelId)) }
                .onSuccess { app.toast("已删除本地超分模型", ToastKind.Ok) }
                .onFailure { app.report(it) }
            reload()
        }
    }

    fun onLevelClick(item: ArnetLevelItem) {
        when {
            item.isBusy -> {
                if (item.progressMessage.isNotBlank()) app.toast(item.progressMessage)
            }
            item.isReady -> {
                overlay.open {
                    TvSidePanel(item.name, { overlay.close() }) {
                        if (item.selected) {
                            PanelItem(
                                "取消默认（切回关闭）",
                                sub = "保留本地模型，播放页画质面板仍可随时开启",
                                focused = true,
                                onClick = { overlay.close(); selectLevel("off") },
                            )
                        } else {
                            PanelItem(
                                "设为默认",
                                sub = "仅对 mpv 内核有效，起播自动启用",
                                focused = true,
                                onClick = { overlay.close(); selectLevel(item.id) },
                            )
                        }
                        PanelItem(
                            "删除模型",
                            sub = "清理本地着色器与就绪标记",
                            danger = true,
                            onClick = { overlay.close(); removeLevel(item.id) },
                        )
                    }
                }
            }
            !snap.busy -> prepare(item.id)
            else -> app.toast("已有超分模型正在准备中")
        }
    }

    @Composable
    fun LevelRow(item: ArnetLevelItem) {
        val sizeText = formatArnetBytes(item.bytes)
        val sub = when {
            item.isBusy && item.progressMessage.isNotBlank() -> item.progressMessage
            item.isFailed && item.error.isNotBlank() -> "失败：${item.error}"
            else -> listOf(item.subtitle, sizeText).filter { it.isNotBlank() }.joinToString(" · ")
        }
        val value = when {
            item.status == "not_installed" -> "下载并准备"
            item.isFailed -> "失败 · 重试"
            else -> arnetStatusLabel(item)
        }
        PanelItem(
            label = item.name,
            sub = sub.ifBlank { null },
            value = value,
            selected = item.selected,
            check = false,
            chevron = item.isReady,
            enabled = !snap.busy || item.isBusy,
            modifier = Modifier.memo("set.arnet.${item.id}"),
            onClick = { onLevelClick(item) },
        )
    }

    Group("ARNet 轻量超分")
    snap.defaultLevels.forEach { LevelRow(it) }
    if (snap.advancedLevels.isNotEmpty()) {
        PanelItem(
            label = "高级设置 · 老番线条修复",
            sub = "面向 480p/720p 或线条模糊老番（Anime4K 已内置于播放页）",
            value = if (advancedExpanded) "收起" else "展开",
            chevron = true,
            modifier = Modifier.memo("set.arnet.adv"),
            onClick = { advancedExpanded = !advancedExpanded },
        )
        if (advancedExpanded) {
            snap.advancedLevels.forEach { LevelRow(it) }
        }
    }
}

@Composable
internal fun SkipGroup() {
    val app = LocalApp.current
    val scope = rememberCoroutineScope()
    var prefs by remember { mutableStateOf<JsonObject?>(null) }
    LaunchedEffect(Unit) { prefs = runCatching { app.call("player.getPlaybackPrefs") }.getOrNull().obj() }
    val p = prefs
    Column {
        if (p == null) { SkelRows(4); return@Column }
        Group("跳过片头片尾")
        listOf(
            Triple("skip_intro", "跳过片头", null), Triple("skip_outro", "跳过片尾", null),
            Triple("skip_auto", "到点自动跳过", "开着就不出按钮,直接跳"),
            Triple("skip_use_online", "服务端没有章节时联网查询", null),
        ).forEach { (k, label, sub) ->
            val on = p.bool(k)
            PanelItem(label, sub = sub, switch = on, modifier = Modifier.memo("set.$k"), onClick = {
                val old = prefs
                prefs = JsonObject(p + (k to JsonPrimitive(!on)))
                scope.launch { runCatching { app.call("player.setPlaybackPrefs", args(k to !on)) }.onFailure { prefs = old; app.report(it) } }
            })
        }
    }
}

// ---------------------------------------------------------------- 字幕与音轨

@Composable
internal fun SubAudioGroup(overlay: Overlay) {
    val app = LocalApp.current
    val scope = rememberCoroutineScope()
    var prefs by remember { mutableStateOf<JsonObject?>(null) }
    LaunchedEffect(Unit) {
        prefs = runCatching { app.call("prefs.getPrefs") }.getOrNull().obj()
        if (!SubStyle.loaded.value) SubStyle.load(app)
    }
    val p = prefs
    fun save(key: String, v: JsonElement) {
        val old = prefs
        prefs = JsonObject((prefs ?: JsonObject(emptyMap())) + (key to v))
        scope.launch { runCatching { app.call("prefs.setPrefs", JsonObject(mapOf(key to v))) }.onFailure { prefs = old; app.report(it) } }
    }
    Column {
        if (p == null) { SkelRows(5); return@Column }
        Group("默认")
        val subOn = p.bool("sub_enabled")
        PanelItem("默认开启字幕", switch = subOn, modifier = Modifier.memo("set.subon"), onClick = { save("sub_enabled", JsonPrimitive(!subOn)) })
        listOf("sub_lang" to "字幕语言", "audio_lang" to "音轨语言").forEach { (k, label) ->
            val cur = p.str(k)?.takeIf { it.isNotBlank() }
            PanelItem(label, value = Langs.firstOrNull { it.second == cur }?.first ?: cur ?: "自动", chevron = true, modifier = Modifier.memo("set.$k"), onClick = {
                overlay.pick(label, Langs, cur) { v -> save(k, v?.let { JsonPrimitive(it) } ?: JsonNull) }
            })
        }
        Group("样式")
        PanelItem("字幕字号", value = "%.1fx".format(SubStyle.scale.doubleValue), step = true, modifier = Modifier.memo("set.subscale"), onStep = { d ->
            scope.launch { SubStyle.set(app, "scale", SubStyle.stepScale(SubStyle.scale.doubleValue, d > 0)) }
        })
        PanelItem("字幕位置", value = SubStyle.position.intValue.toString(), step = true, modifier = Modifier.memo("set.subpos"), onStep = { d ->
            scope.launch { SubStyle.set(app, "position", SubStyle.stepPos(SubStyle.position.intValue, d > 0)) }
        })
        PanelItem("字幕描边", value = "%.1f".format(SubStyle.border.doubleValue), step = true, modifier = Modifier.memo("set.subborder"), onStep = { d ->
            scope.launch { SubStyle.set(app, "border_size", SubStyle.stepBorder(SubStyle.border.doubleValue, d > 0)) }
        })
        PanelItem("字幕粗体", switch = SubStyle.bold.value, modifier = Modifier.memo("set.subbold"), onClick = {
            scope.launch { SubStyle.set(app, "bold", !SubStyle.bold.value) }
        })
        PanelItem("字号跟窗口缩放", switch = SubStyle.scaleByWindow.value, modifier = Modifier.memo("set.subwin"), onClick = {
            scope.launch { SubStyle.set(app, "scale_by_window", !SubStyle.scaleByWindow.value) }
        })
        OnlineSubtitlesSettingsGroup(overlay)
    }
}

