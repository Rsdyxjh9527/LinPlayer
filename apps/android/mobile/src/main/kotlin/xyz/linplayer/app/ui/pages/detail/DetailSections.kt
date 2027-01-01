package xyz.linplayer.app.ui.pages

import xyz.linplayer.app.ui.components.OptRow
import xyz.linplayer.app.data.ToastKind
import xyz.linplayer.app.ui.components.Dim2
import xyz.linplayer.app.ui.components.LpDialog
import xyz.linplayer.app.ui.components.Hairline
import xyz.linplayer.app.ui.Route
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import xyz.linplayer.app.data.arr
import xyz.linplayer.app.data.obj
import xyz.linplayer.app.data.str
import androidx.navigation.NavController
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import xyz.linplayer.app.data.AppState
import xyz.linplayer.app.data.Item
import xyz.linplayer.app.ui.components.Layer
import xyz.linplayer.app.ui.components.LpPill
import xyz.linplayer.app.ui.components.LpSheet
import xyz.linplayer.app.ui.components.NetImage
import xyz.linplayer.app.ui.components.PrimaryButton
import xyz.linplayer.app.ui.components.SectionTitle
import xyz.linplayer.app.ui.components.pressable
import xyz.linplayer.app.ui.theme.Dim
import xyz.linplayer.app.ui.theme.Lp
import xyz.linplayer.app.ui.theme.LpIcons
import xyz.linplayer.app.ui.theme.LpRadius
import xyz.linplayer.app.ui.theme.Sp
import xyz.linplayer.app.ui.theme.lpPressScale
import xyz.linplayer.app.ui.theme.tnum

/* ───────────────────────────── 分集卡带 & 全部剧集抽屉 ───────────────────────────── */

private val EpCardW = 176.dp

/**
 * 16:9 横滑分集卡带（剧集详情页与单集详情页直接复用）。
 * 单集页开启 `autoScrollToCurrent = true` 时自动滚至并高亮当前集。
 */
@Composable
internal fun EpisodeCarousel(
    app: AppState,
    episodes: List<Item>,
    currentId: String,
    autoScrollToCurrent: Boolean,
    onOpen: (Item) -> Unit,
) {
    val rowState = rememberLazyListState()
    LaunchedEffect(episodes, currentId, autoScrollToCurrent) {
        if (!autoScrollToCurrent || episodes.isEmpty()) return@LaunchedEffect
        val idx = episodes.indexOfFirst { it.id == currentId }
        if (idx >= 0) rowState.scrollToItem(idx)
    }

    val h = with(LocalDensity.current) {
        EpCardW * 9 / 16 + Sp.x8 + 16.sp.toDp() + 18.sp.toDp() * 2 + 16.sp.toDp() + Sp.x6
    }

    LazyRow(
        state = rowState,
        modifier = Modifier.fillMaxWidth().height(h),
        contentPadding = PaddingValues(horizontal = Sp.x16),
        horizontalArrangement = Arrangement.spacedBy(Sp.x10),
    ) {
        itemsIndexed(episodes, key = { _, e -> e.id }, contentType = { _, _ -> "ep" }) { i, ep ->
            EpisodeCard(
                app = app,
                ep = ep,
                index = i,
                current = ep.id == currentId,
                onOpen = { onOpen(ep) },
            )
        }
    }
}

@Composable
private fun EpisodeCard(
    app: AppState,
    ep: Item,
    index: Int,
    current: Boolean,
    onOpen: () -> Unit,
) {
    val c = Lp.colors
    val epNo = ep.episodeNo ?: (index + 1).toLong()

    Column(
        modifier = Modifier.width(EpCardW).pressable(onOpen),
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .aspectRatio(16f / 9f)
                .clip(RoundedCornerShape(LpRadius.card))
                .then(
                    if (current) Modifier.border(2.dp, c.primaryBg, RoundedCornerShape(LpRadius.card))
                    else Modifier,
                ),
        ) {
            NetImage(
                url = app.itemImageUrl(ep, "Primary", 330),
                desc = ep.name,
                m = Modifier.fillMaxSize(),
                corner = LpRadius.card,
            )
            if (ep.played) {
                Box(
                    modifier = Modifier
                        .align(Alignment.TopEnd)
                        .padding(Sp.x6)
                        .size(18.dp)
                        .clip(RoundedCornerShape(LpRadius.pill))
                        .background(c.ok),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        LpIcons.check,
                        contentDescription = "已看",
                        modifier = Modifier.size(11.dp),
                        tint = Color.White,
                    )
                }
            }
            if (ep.progress > 0f) {
                Box(
                    modifier = Modifier
                        .align(Alignment.BottomCenter)
                        .fillMaxWidth()
                        .height(22.dp)
                        .background(
                            Brush.verticalGradient(listOf(Color.Transparent, Color(0xA6000000))),
                        ),
                )
                Box(
                    modifier = Modifier
                        .align(Alignment.BottomStart)
                        .fillMaxWidth()
                        .padding(horizontal = Sp.x8, vertical = Sp.x6)
                        .height(2.5.dp)
                        .clip(RoundedCornerShape(LpRadius.pill))
                        .background(Color(0x40FFFFFF)),
                ) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth(ep.progress.coerceIn(0f, 1f))
                            .height(2.5.dp)
                            .clip(RoundedCornerShape(LpRadius.pill))
                            .background(Color.White),
                    )
                }
            }
        }
        Spacer(Modifier.height(Sp.x8))
        Text(
            text = "EP %02d".format(epNo),
            color = if (current) c.fg else c.fg3,
            style = Lp.type.metaNum.copy(
                fontWeight = if (current) FontWeight.Bold else FontWeight.SemiBold,
            ),
            maxLines = 1,
        )
        Text(
            text = ep.name,
            color = c.fg,
            fontSize = 13.sp,
            lineHeight = 18.sp,
            fontWeight = FontWeight.Medium,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
        )
        val durText = when {
            ep.progress > 0f && ep.runtimeSecs > 0 -> "还剩 ${fmtDur(ep.runtimeSecs - ep.resumeSecs)}"
            ep.runtimeSecs > 0 -> fmtDur(ep.runtimeSecs)
            else -> ""
        }
        if (durText.isNotEmpty()) {
            Text(
                text = durText,
                color = c.fg3,
                style = Lp.type.metaNum,
                maxLines = 1,
            )
        }
    }
}

private const val EP_RANGE_SIZE = 50

/** 全部剧集无边框底部抽屉：超长剧集按 50 集分段（1-50, 51-100…）。 */
@Composable
internal fun AllEpisodesSheet(
    app: AppState,
    seasonName: String?,
    episodes: List<Item>,
    currentId: String,
    onPick: (Item) -> Unit,
    onDismiss: () -> Unit,
) {
    val c = Lp.colors
    val rangeCount = ((episodes.size - 1).coerceAtLeast(0) / EP_RANGE_SIZE) + 1
    val initialRange = remember(episodes, currentId) {
        val idx = episodes.indexOfFirst { it.id == currentId }
        if (idx >= 0) idx / EP_RANGE_SIZE else 0
    }
    var rangeIdx by remember(episodes) { mutableIntStateOf(initialRange) }
    val slice = remember(episodes, rangeIdx) {
        val start = rangeIdx * EP_RANGE_SIZE
        val end = minOf(start + EP_RANGE_SIZE, episodes.size)
        if (start < end) episodes.subList(start, end) else emptyList()
    }
    val sheetTitle = seasonName?.let { "$it · 全部 ${episodes.size} 集" } ?: "全部 ${episodes.size} 集"

    LpSheet(onDismiss = onDismiss, title = sheetTitle) {
        Column(Modifier.fillMaxWidth().heightIn(max = 480.dp)) {
            if (rangeCount > 1) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState())
                        .padding(bottom = Sp.x12),
                    horizontalArrangement = Arrangement.spacedBy(Sp.x8),
                ) {
                    repeat(rangeCount) { idx ->
                        val from = idx * EP_RANGE_SIZE + 1
                        val to = minOf((idx + 1) * EP_RANGE_SIZE, episodes.size)
                        LpPill(
                            text = "$from-$to",
                            selected = idx == rangeIdx,
                            onClick = { rangeIdx = idx },
                        )
                    }
                }
            }
            LazyColumn(
                modifier = Modifier.fillMaxWidth().weight(1f, fill = false),
                verticalArrangement = Arrangement.spacedBy(Sp.x8),
            ) {
                itemsIndexed(slice, key = { _, e -> e.id }) { localIdx, ep ->
                    val globalIdx = rangeIdx * EP_RANGE_SIZE + localIdx
                    val epNo = ep.episodeNo ?: (globalIdx + 1).toLong()
                    val isCur = ep.id == currentId
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(LpRadius.card))
                            .background(if (isCur) c.s2 else c.s1)
                            .pressable({ onPick(ep) })
                            .padding(Sp.x8),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Box(
                            modifier = Modifier
                                .width(104.dp)
                                .aspectRatio(16f / 9f)
                                .clip(RoundedCornerShape(LpRadius.tag)),
                        ) {
                            NetImage(
                                url = app.itemImageUrl(ep, "Primary", 220),
                                desc = ep.name,
                                m = Modifier.fillMaxSize(),
                                corner = LpRadius.tag,
                            )
                            if (ep.progress > 0f) {
                                Box(
                                    Modifier
                                        .align(Alignment.BottomCenter)
                                        .fillMaxWidth()
                                        .height(22.dp)
                                        .background(
                                            Brush.verticalGradient(
                                                listOf(Color.Transparent, Color(0xB3000000)),
                                            ),
                                        ),
                                )
                                Box(
                                    Modifier
                                        .align(Alignment.BottomStart)
                                        .fillMaxWidth()
                                        .height(2.5.dp)
                                        .background(Color(0x40FFFFFF)),
                                ) {
                                    Box(
                                        Modifier
                                            .fillMaxWidth(ep.progress.coerceIn(0f, 1f))
                                            .height(2.5.dp)
                                            .background(Color.White),
                                    )
                                }
                            }
                        }
                        Spacer(Modifier.width(Sp.x12))
                        Column(Modifier.weight(1f)) {
                            Text(
                                text = "EP %02d".format(epNo),
                                color = if (isCur) c.fg else c.fg3,
                                style = Lp.type.metaNum.copy(fontWeight = FontWeight.SemiBold),
                            )
                            Text(
                                text = ep.name,
                                color = c.fg,
                                style = Lp.type.body.copy(fontWeight = FontWeight.Medium),
                                maxLines = 2,
                                overflow = TextOverflow.Ellipsis,
                            )
                            if (ep.runtimeSecs > 0) {
                                Text(
                                    text = fmtDur(ep.runtimeSecs),
                                    color = c.fg3,
                                    style = Lp.type.metaNum,
                                )
                            }
                        }
                        if (ep.played) {
                            Icon(
                                LpIcons.check,
                                contentDescription = "已看",
                                modifier = Modifier.padding(start = Sp.x8).size(16.dp),
                                tint = c.ok,
                            )
                        }
                    }
                }
            }
        }
    }
}

/* ───────────────────────────── 演职人员 & 媒体信息 ───────────────────────────── */

@Composable
internal fun CastRow(
    app: AppState,
    people: List<Person>,
    onPersonClick: (Person) -> Unit,
) {
    val c = Lp.colors
    SectionTitle("演职人员")
    LazyRow(
        modifier = Modifier.fillMaxWidth(),
        contentPadding = PaddingValues(horizontal = Sp.x16),
        horizontalArrangement = Arrangement.spacedBy(Sp.x10),
    ) {
        items(people.take(20), key = { "${it.id}:${it.name}:${it.role.orEmpty()}" }) { p ->
            val src = remember { MutableInteractionSource() }
            Column(
                modifier = Modifier
                    .width(86.dp)
                    .lpPressScale(src)
                    .clip(RoundedCornerShape(LpRadius.card))
                    .clickable(interactionSource = src, indication = null) { onPersonClick(p) },
            ) {
                NetImage(
                    url = p.imageUrl?.let { app.proxiedImage(it, 220) }
                        ?: app.imageUrl(p.id, "Primary", 220),
                    desc = p.name,
                    m = Modifier
                        .fillMaxWidth()
                        .aspectRatio(2f / 3f),
                    corner = LpRadius.card,
                    scale = ContentScale.Crop,
                )
                Spacer(Modifier.height(Sp.x6))
                Text(
                    text = p.name,
                    color = c.fg,
                    fontSize = 12.sp,
                    lineHeight = 16.sp,
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                if (!p.role.isNullOrBlank()) {
                    Text(
                        text = p.role,
                        color = c.fg3,
                        fontSize = 11.sp,
                        lineHeight = 14.sp,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }
    }
}

/** 媒体信息卡（按常规 / 视频 / 音频 / 字幕分组，无描边 `s1` 层级 + `tnum` 数字）。 */
@Composable
internal fun MediaCards(v: Version) {
    val video = v.of("Video").firstOrNull()
    val audio = v.of("Audio")
    val subs = v.of("Subtitle")

    InfoCard(
        title = "常规",
        summary = listOfNotNull(v.container?.uppercase(), fmtSize(v.sizeBytes)).joinToString(" · "),
        rows = listOfNotNull(
            v.container?.let { "容器" to it.uppercase() },
            fmtRate(v.bitrate)?.let { "总比特率" to it },
            v.sizeBytes?.let { "文件大小" to fmtSize(it).orEmpty() },
        ),
    )

    if (video != null) {
        InfoCard(
            title = "视频",
            summary = listOfNotNull(
                video.codec.uppercase(),
                video.height?.let { "${it}p" },
            ).joinToString(" · "),
            rows = listOfNotNull(
                "编解码器" to listOfNotNull(video.codec.uppercase(), video.profile).joinToString(" "),
                video.width?.let { w -> video.height?.let { h -> "分辨率" to "$w × $h" } },
                video.fps?.takeIf { it > 0 }?.let { "帧率" to "%.3f fps".format(it) },
                video.range?.let { "动态范围" to it },
                fmtRate(video.bitrate)?.let { "比特率" to it },
            ),
        )
    }

    audio.forEachIndexed { i, a ->
        InfoCard(
            title = if (audio.size > 1) "音频 ${i + 1}" else "音频",
            summary = listOfNotNull(langCn(a.lang), a.codec.uppercase()).joinToString(" · "),
            rows = listOfNotNull(
                "编解码器" to listOfNotNull(a.codec.uppercase(), a.profile).joinToString(" "),
                a.layout?.let { "声道" to it } ?: a.channels?.let { "声道数" to it.toString() },
                langCn(a.lang)?.let { "语言" to it },
                fmtRate(a.bitrate)?.let { "比特率" to it },
            ),
        )
    }

    if (subs.isNotEmpty()) {
        InfoCard(
            title = "字幕",
            summary = "${subs.size} 条",
            rows = subs.take(8).map { s ->
                (langCn(s.lang) ?: s.codec.uppercase()) to
                    listOfNotNull(s.codec.uppercase(), if (s.isExternal) "外挂" else "内封")
                        .joinToString(" · ")
            },
        )
    }
}

@Composable
private fun InfoCard(title: String, summary: String, rows: List<Pair<String, String>>) {
    val c = Lp.colors
    if (rows.isEmpty()) return
    Layer(
        m = Modifier.padding(start = Sp.x16, end = Sp.x16, bottom = Sp.x10),
        corner = LpRadius.card,
    ) {
        Column {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = Sp.x16, end = Sp.x16, top = Sp.x12, bottom = Sp.x6),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(title, color = c.fg, style = Lp.type.body.copy(fontWeight = FontWeight.SemiBold))
                Spacer(Modifier.weight(1f))
                Text(summary, color = c.fg3, style = Lp.type.metaNum, maxLines = 1)
            }
            rows.forEachIndexed { i, (k, val2) ->
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(
                            start = Sp.x16,
                            end = Sp.x16,
                            top = Sp.x4,
                            bottom = if (i == rows.lastIndex) Sp.x12 else Sp.x4,
                        ),
                ) {
                    Text(k, color = c.fg3, style = Lp.type.meta)
                    Spacer(Modifier.weight(1f))
                    Text(
                        text = val2,
                        color = c.fg2,
                        style = Lp.type.metaNum,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        textAlign = TextAlign.End,
                    )
                }
            }
        }
    }
}

/* ───────────────────────────── 小工具 ───────────────────────────── */

internal fun videoQualityBadges(v: Version?): List<String> {
    val video = v?.of("Video")?.firstOrNull() ?: return emptyList()
    return buildList {
        val w = video.width ?: 0L
        val h = video.height ?: 0L
        if (w >= 3800L || h >= 2000L) add("4K")
        val range = video.range?.uppercase().orEmpty()
        when {
            "DOVI" in range || "DOLBY" in range || range == "DV" -> add("DV")
            "HDR" in range || "HLG" in range -> add("HDR")
        }
    }
}



@Composable
internal fun WatchPartyCreatedSheet(
    party: CreatedWatchParty,
    onCopyInvite: () -> Unit,
    onPlay: () -> Unit,
    onDismiss: () -> Unit,
) {
    val c = Lp.colors
    LpSheet(
        onDismiss = onDismiss,
        title = "同看房间已创建",
    ) {
        Column(
            modifier = Modifier.fillMaxWidth(),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            if (party.title.isNotBlank()) {
                Text(
                    text = party.title,
                    color = c.fg2,
                    style = Lp.type.body,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    textAlign = TextAlign.Center,
                    modifier = Modifier.fillMaxWidth(),
                )
                Spacer(Modifier.height(Sp.x16))
            }
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(LpRadius.card))
                    .background(c.s2)
                    .border(Dim.hairline, c.line, RoundedCornerShape(LpRadius.card))
                    .padding(horizontal = Sp.x16, vertical = Sp.x16),
                horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Text(
                    text = "房间邀请码",
                    color = c.fg3,
                    style = Lp.type.meta,
                )
                Spacer(Modifier.height(Sp.x6))
                Text(
                    text = party.invite.ifBlank { "—" },
                    color = c.fg,
                    style = Lp.type.display.tnum().copy(
                        fontFamily = FontFamily.Monospace,
                        letterSpacing = 4.sp,
                    ),
                    textAlign = TextAlign.Center,
                )
                if (party.invite.isNotBlank()) {
                    Spacer(Modifier.height(Sp.x12))
                    LpPill(
                        text = "复制邀请码",
                        selected = false,
                        onClick = onCopyInvite,
                    )
                }
            }
            Spacer(Modifier.height(Sp.x16))
            PrimaryButton(
                text = "立即进入播放",
                icon = LpIcons.play,
                onClick = onPlay,
                m = Modifier.fillMaxWidth(),
            )
            Spacer(Modifier.height(Sp.x6))
        }
    }
}

@Composable
internal fun DetailBottomSheets(
    nav: NavController,
    app: AppState,
    scope: kotlinx.coroutines.CoroutineScope,
    sheet: String?,
    onDismissSheet: () -> Unit,
    curSeasonName: String?,
    episodes: List<Item>,
    currentItemId: String,
    isEpisode: Boolean,
    onSelectItemId: (String) -> Unit,
    createdParty: CreatedWatchParty?,
    onCopyInvite: (String) -> Unit,
    title: String,
    sourceKind: String?,
    sessServer: String,
    routeType: String,
    showRematch: Boolean,
    onShowRematch: (Boolean) -> Unit,
    currentIs4k: Boolean = false,
) {
    var confirmDelete by remember { mutableStateOf(false) }
    var deleting by remember { mutableStateOf(false) }
    var confirmRescrape by remember { mutableStateOf(false) }
    var rescraping by remember { mutableStateOf(false) }
    var rescrapeJob by remember { mutableStateOf<String?>(null) }
    var rescrapeStatusLine by remember { mutableStateOf("") }

    // 单部重刮轮询:5 秒一次、上限 360 次(约 30 分钟)。完成后按番号搜新条目
    // 切过去刷新详情(文件夹重建后条目 id 可能变);搜不到就提示退出重进。
    LaunchedEffect(rescrapeJob) {
        val j = rescrapeJob ?: return@LaunchedEffect
        val code = xyz.linplayer.app.ui.player.extractJavCode(title).orEmpty()
        var misses = 0
        repeat(360) {
            delay(5_000)
            val res = runCatching { app.call("library.scrapeStatus", args("job" to j)) }
                .getOrNull()?.obj()
            if (res == null) {
                if (++misses >= 3) rescrapeStatusLine = "暂时查不到进度,还在重试…(任务在服务器继续处理)"
                return@repeat
            }
            misses = 0
            val msg = res.str("message").orEmpty()
            when (res.str("status")) {
                "running" -> rescrapeStatusLine = msg
                "done" -> {
                    rescraping = false
                    confirmRescrape = false
                    rescrapeStatusLine = ""
                    app.toast("$code 重新刮削完成", ToastKind.Ok)
                    val found = runCatching {
                        app.call(
                            "emby.search",
                            args("query" to code, "types" to jsonArrayOf(listOf("Movie")), "limit" to 50),
                        ).arr().mapNotNull { it.obj() }
                            .filter {
                                xyz.linplayer.app.ui.player.extractJavCode(it.str("name") ?: "") == code
                            }
                    }.getOrDefault(emptyList())
                    val target = found.firstOrNull {
                        (it.str("path") ?: "").contains("精品4K") == currentIs4k
                    } ?: found.firstOrNull()
                    val newId = target?.str("id")
                    if (!newId.isNullOrBlank() && newId != currentItemId) {
                        onSelectItemId(newId)
                    } else {
                        scope.launch { app.refreshSession() }
                        app.toast("退出详情页重新进入即可看到新封面与简介", ToastKind.Ok)
                    }
                    return@LaunchedEffect
                }
                "failed" -> {
                    rescraping = false
                    rescrapeStatusLine = msg.ifBlank { "重新刮削失败,原元数据未受影响" }
                    return@LaunchedEffect
                }
                else -> if (msg.isNotBlank()) rescrapeStatusLine = msg
            }
        }
        if (rescraping) {
            rescraping = false
            rescrapeStatusLine = "还在处理中(已等约 30 分钟),任务在服务器继续跑,稍后退出重进查看。"
        }
    }
    when (sheet) {
        "allEpisodes" -> AllEpisodesSheet(
            app = app,
            seasonName = curSeasonName,
            episodes = episodes,
            currentId = currentItemId,
            onPick = { ep ->
                onDismissSheet()
                if (ep.id != currentItemId) {
                    if (isEpisode) {
                        onSelectItemId(ep.id)
                    } else {
                        nav.navigate(Route.Detail(ep.id, "Episode"))
                    }
                }
            },
            onDismiss = onDismissSheet,
        )

        "watchPartyCreated" -> {
            val party = createdParty
            if (party != null) {
                WatchPartyCreatedSheet(
                    party = party,
                    onCopyInvite = { onCopyInvite(party.invite) },
                    onPlay = {
                        onDismissSheet()
                        nav.navigate(Route.Player(party.itemId, party.title))
                    },
                    onDismiss = onDismissSheet,
                )
            }
        }

        "more" -> LpSheet(onDismiss = onDismissSheet, title = title.ifBlank { "更多" }) {
            Column {
                if (isLocalOrCloudKind(sourceKind) && sessServer.isNotBlank()) {
                    OptRow(
                        label = "重新识别",
                        sub = "手动搜索 TMDB 修正海报与元数据",
                        onClick = {
                            onDismissSheet()
                            onShowRematch(true)
                        },
                    )
                    Hairline(Modifier.padding(start = Sp.x16))
                }
                val deleteCode = xyz.linplayer.app.ui.player.extractJavCode(title)
                if (deleteCode != null) {
                    OptRow(
                        label = "重新刮削",
                        sub = "服务器重跑刮削流程更新封面、标题、评分与简介",
                        onClick = {
                            onDismissSheet()
                            confirmRescrape = true
                        },
                    )
                    Hairline(Modifier.padding(start = Sp.x16))
                    OptRow(
                        label = "删除视频",
                        sub = "同步删除 Emby 条目与 115 原文件（进回收站）",
                        onClick = {
                            onDismissSheet()
                            confirmDelete = true
                        },
                    )
                    Hairline(Modifier.padding(start = Sp.x16))
                }
                OptRow(
                    label = "屏蔽这个条目",
                    onClick = {
                        onDismissSheet()
                        scope.launch {
                            runCatching {
                                app.call(
                                    "emby.setBlocked",
                                    args("id" to currentItemId, "name" to title, "blocked" to true),
                                )
                            }.onSuccess { nav.popBackStack() }.onFailure { app.report(it) }
                        }
                    },
                    sub = "从首页与媒体库中隐藏",
                )
            }
        }
    }

    if (confirmDelete) {
        val code = xyz.linplayer.app.ui.player.extractJavCode(title).orEmpty()
        LpDialog({ if (!deleting) confirmDelete = false }, "删除视频") {
            Column {
                Dim2(
                    "将删除 $code 的${if (currentIs4k) "4K" else "普通"}版：Emby 条目移除，115 原文件进回收站（可在 115 回收站恢复）。同番号的其他画质版本不受影响。",
                )
                Spacer(Modifier.height(Sp.x16))
                OptRow(
                    label = if (deleting) "删除中…" else "确认删除",
                    sub = "只删当前这一份",
                    onClick = {
                        if (deleting) return@OptRow
                        deleting = true
                        scope.launch {
                            runCatching {
                                app.call(
                                    "library.deleteVideo",
                                    args("code" to code, "is4k" to currentIs4k),
                                )
                            }.onSuccess {
                                confirmDelete = false
                                deleting = false
                                app.toast("已删除 $code，115 原文件已进回收站", ToastKind.Ok)
                                nav.popBackStack()
                            }.onFailure {
                                deleting = false
                                app.report(it)
                            }
                        }
                    },
                )
                OptRow(label = "取消", onClick = { if (!deleting) confirmDelete = false })
            }
        }
    }

    if (confirmRescrape) {
        val code = xyz.linplayer.app.ui.player.extractJavCode(title).orEmpty()
        LpDialog({ if (!rescraping) confirmRescrape = false }, "重新刮削") {
            Column {
                Dim2(
                    "服务器将备份 $code 的旧元数据后重跑刮削全流程(封面、中文标题、评分、简介、剧照),有 4K 版会同步更新。115 原文件不动;重刮失败会自动恢复原元数据。整个过程几分钟到十几分钟。",
                )
                if (rescrapeStatusLine.isNotBlank()) {
                    Spacer(Modifier.height(Sp.x12))
                    Dim2(rescrapeStatusLine)
                }
                Spacer(Modifier.height(Sp.x16))
                OptRow(
                    label = if (rescraping) "重新刮削中…" else "确认重新刮削",
                    sub = "期间可关闭弹窗,任务在服务器继续跑",
                    onClick = {
                        if (rescraping) return@OptRow
                        rescraping = true
                        rescrapeStatusLine = "正在通知服务器开始重新刮削…"
                        scope.launch {
                            runCatching {
                                app.call("library.rescrape", args("code" to code)).obj()
                            }.onSuccess { res ->
                                rescrapeStatusLine = res?.str("message").orEmpty()
                                    .ifBlank { "已开始重新刮削…" }
                                rescrapeJob = res?.str("job")
                                if (rescrapeJob.isNullOrBlank()) rescraping = false
                            }.onFailure {
                                rescraping = false
                                rescrapeStatusLine = ""
                                app.report(it)
                            }
                        }
                    },
                )
                OptRow(label = "关闭", onClick = { confirmRescrape = false })
            }
        }
    }

    if (showRematch && sessServer.isNotBlank()) {
        RematchSheet(
            serverId = sessServer,
            targetId = currentItemId,
            initialQuery = title,
            initialMediaType = if (routeType == "Series" || routeType == "Episode") "tv" else "movie",
            onDismiss = { onShowRematch(false) },
            onApplied = { newId ->
                if (newId.isNotBlank() && newId != currentItemId) {
                    onSelectItemId(newId)
                } else {
                    scope.launch { app.refreshSession() }
                }
            },
        )
    }
}
