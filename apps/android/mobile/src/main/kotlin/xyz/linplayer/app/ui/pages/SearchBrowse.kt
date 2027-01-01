package xyz.linplayer.app.ui.pages

import androidx.compose.foundation.background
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
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import xyz.linplayer.app.data.Account
import xyz.linplayer.app.data.Block
import xyz.linplayer.app.data.Item
import xyz.linplayer.app.data.LocalApp
import xyz.linplayer.app.data.Page
import xyz.linplayer.app.data.arr
import xyz.linplayer.app.data.block
import xyz.linplayer.app.data.obj
import xyz.linplayer.app.data.str
import xyz.linplayer.app.data.strList
import xyz.linplayer.app.ui.components.Dim3
import xyz.linplayer.app.ui.components.MediaCard
import xyz.linplayer.app.ui.components.Skeleton
import xyz.linplayer.app.ui.theme.Lp
import xyz.linplayer.app.ui.theme.LpRadius
import xyz.linplayer.app.ui.theme.Sp
import xyz.linplayer.app.ui.theme.lpPressScale
import xyz.linplayer.app.ui.theme.rememberPosterColumns

/**
 * 搜索页筛选浏览:没输关键词时按
 * 媒体库(服务器)/分类/排序/类型/地区/年份 一排排筛,下面海报网格。
 */
private data class BrowseCategory(val label: String, val types: List<String>, val genres: List<String>)

private val BROWSE_CATEGORIES = listOf(
    BrowseCategory("全部", emptyList(), emptyList()),
    BrowseCategory("电视剧", listOf("Series"), emptyList()),
    BrowseCategory("电影", listOf("Movie"), emptyList()),
    BrowseCategory("动漫", emptyList(), listOf("动画", "动漫", "Animation", "Anime")),
    BrowseCategory("综艺", listOf("Series"), listOf("综艺", "Reality", "真人秀", "Talk")),
    BrowseCategory("演唱会", emptyList(), listOf("音乐", "演唱会", "Music", "Concert")),
)

private val BROWSE_SORTS = listOf(
    "最新更新" to "DateLastContentAdded",
    "最新上映" to "PremiereDate",
    "影片评分" to "CommunityRating",
)

// 地区:显示名 to Emby ProductionLocations 可能的写法(中英文别名任一命中)
private val BROWSE_REGIONS = listOf(
    "全部地区" to emptyList(),
    "中国大陆" to listOf("中国大陆", "China", "Mainland China", "CN"),
    "中国香港" to listOf("中国香港", "Hong Kong", "HK"),
    "中国台湾" to listOf("中国台湾", "Taiwan", "TW"),
    "新加坡" to listOf("新加坡", "Singapore", "SG"),
    "美国" to listOf("美国", "United States of America", "USA", "US"),
    "日本" to listOf("日本", "Japan", "JP"),
    "韩国" to listOf("韩国", "South Korea", "Korea", "KR"),
    "英国" to listOf("英国", "United Kingdom", "UK", "GB"),
    "法国" to listOf("法国", "France", "FR"),
    "德国" to listOf("德国", "Germany", "DE"),
    "印度" to listOf("印度", "India", "IN"),
    "泰国" to listOf("泰国", "Thailand", "TH"),
)

private const val BROWSE_PAGE = 60

@Composable
internal fun SearchBrowse(onOpen: (Item) -> Unit) {
    val app = LocalApp.current
    val scope = rememberCoroutineScope()

    var accounts by remember { mutableStateOf<List<Account>>(emptyList()) }
    var category by remember { mutableIntStateOf(0) }
    var sort by remember { mutableIntStateOf(0) }
    var genre by remember { mutableStateOf<String?>(null) }
    var region by remember { mutableIntStateOf(0) }
    var year by remember { mutableStateOf<Int?>(null) }
    var genres by remember { mutableStateOf<List<String>>(emptyList()) }
    var years by remember { mutableStateOf<List<Int>>(emptyList()) }

    var items by remember { mutableStateOf<List<Item>>(emptyList()) }
    var total by remember { mutableStateOf<Long?>(null) }
    var loading by remember { mutableStateOf(true) }
    var loadingMore by remember { mutableStateOf(false) }
    var rawFetched by remember { mutableIntStateOf(0) }
    var reloadTick by remember { mutableIntStateOf(0) }

    val filterKey = "$category|$sort|${genre.orEmpty()}|$region|${year ?: 0}|$reloadTick"

    LaunchedEffect(reloadTick) {
        accounts = Account.list(
            runCatching { app.call("account.listAccounts") }.getOrNull(),
        ).filter { it.plugin == null }
        val f = runCatching { app.call("emby.getFilters", args("parent_id" to "")).obj() }.getOrNull()
        if (f != null) {
            genres = f.strList("genres")
            years = f["years"].arr().mapNotNull {
                (it as? JsonPrimitive)?.content?.toIntOrNull()
            }.sortedDescending()
        }
    }

    suspend fun fetch(offset: Int) {
        val cat = BROWSE_CATEGORIES[category]
        val q = buildMap<String, Any> {
            put("start_index", offset)
            put("limit", BROWSE_PAGE)
            put("sort_by", BROWSE_SORTS[sort].second)
            put("sort_order", "Descending")
            if (cat.types.isNotEmpty()) put("types", jsonArrayOf(cat.types))
            val gs = (cat.genres + listOfNotNull(genre)).distinct()
            if (gs.isNotEmpty()) put("genres", jsonArrayOf(gs))
            val locs = BROWSE_REGIONS[region].second
            if (locs.isNotEmpty()) put("locations", jsonArrayOf(locs))
            year?.let { put("years", JsonArray(listOf(JsonPrimitive(it)))) }
        }
        val a = buildMap<String, Any> {
            put("parent_id", "")
            put("query", args(*q.toList().toTypedArray()))
        }
        when (val r = app.block("emby.listItemsPage", args(*a.toList().toTypedArray()))) {
            is Block.Ok -> {
                val p = Page.from(r.value)
                rawFetched = offset + p.items.size
                // 同一部片在分类库和精选合集各有一份,按番号去重
                val merged = if (offset == 0) p.items else items + p.items
                items = merged.distinctBy {
                    xyz.linplayer.app.ui.player.extractJavCode(it.name) ?: it.name
                }
                total = p.total
            }
            is Block.Fail -> if (offset == 0) {
                items = emptyList()
                total = 0
                app.toast(r.message)
            }
            else -> Unit
        }
    }

    LaunchedEffect(filterKey) {
        loading = true
        items = emptyList()
        total = null
        fetch(0)
        loading = false
    }

    Column(Modifier.fillMaxSize()) {
        // 媒体库(服务器)
        FilterRow(
            label = "媒体库",
            options = accounts.map { it.remark?.takeIf { r -> r.isNotBlank() } ?: it.name },
            selected = accounts.indexOfFirst { it.isActive },
            onPick = { i ->
                val a = accounts[i]
                if (!a.isActive) scope.launch {
                    runCatching { app.call("account.setActiveServer", args("server_id" to a.id)) }
                        .onSuccess {
                            app.refreshSession()
                            reloadTick++
                        }
                        .onFailure { app.report(it) }
                }
            },
        )
        FilterRow(
            label = "全部",
            options = BROWSE_CATEGORIES.map { it.label },
            selected = category,
            onPick = { category = it },
        )
        FilterRow(
            label = "排序",
            options = BROWSE_SORTS.map { it.first },
            selected = sort,
            onPick = { sort = it },
        )
        if (genres.isNotEmpty()) {
            FilterRow(
                label = "类型",
                options = listOf("全部类型") + genres,
                selected = if (genre == null) 0 else genres.indexOf(genre) + 1,
                onPick = { genre = if (it == 0) null else genres[it - 1] },
            )
        }
        FilterRow(
            label = "地区",
            options = BROWSE_REGIONS.map { it.first },
            selected = region,
            onPick = { region = it },
        )
        if (years.isNotEmpty()) {
            FilterRow(
                label = "年份",
                options = listOf("全部年份") + years.map { it.toString() },
                selected = if (year == null) 0 else years.indexOf(year) + 1,
                onPick = { year = if (it == 0) null else years[it - 1] },
            )
        }

        val cols = rememberPosterColumns()
        when {
            loading -> BrowseGridSkeleton()
            items.isEmpty() -> Dim3(
                "这个筛选下没有片子,换个条件试试",
                Modifier.padding(horizontal = Sp.x16, vertical = Sp.x16),
            )
            else -> LazyColumn(
                Modifier.fillMaxSize(),
                contentPadding = PaddingValues(
                    start = Sp.x16, end = Sp.x16, top = Sp.x8, bottom = Sp.x26,
                ),
                verticalArrangement = Arrangement.spacedBy(Sp.x12),
            ) {
                val rows = (items.size + cols - 1) / cols
                items(rows) { r ->
                    Row(horizontalArrangement = Arrangement.spacedBy(Sp.x10)) {
                        (0 until cols).forEach { cIdx ->
                            val i = r * cols + cIdx
                            if (i < items.size) {
                                val it2 = items[i]
                                MediaCard(
                                    it2,
                                    app.imageUrl(it2.id, "Primary", 330, it2.primaryImageTag),
                                    { onOpen(it2) },
                                    Modifier.weight(1f),
                                    menu = null,
                                )
                            } else {
                                Spacer(Modifier.weight(1f))
                            }
                        }
                    }
                }
                if (total != null && rawFetched < (total ?: 0L)) {
                    item("more") {
                        Box(
                            Modifier.fillMaxWidth().padding(vertical = Sp.x8),
                            contentAlignment = Alignment.Center,
                        ) {
                            val src = remember { MutableInteractionSource() }
                            Text(
                                text = if (loadingMore) "加载中…" else "加载更多（${items.size} / $total）",
                                color = Lp.colors.accent,
                                fontSize = 13.sp,
                                fontWeight = FontWeight.SemiBold,
                                modifier = Modifier
                                    .lpPressScale(src)
                                    .clip(RoundedCornerShape(LpRadius.pill))
                                    .background(Lp.colors.s3)
                                    .clickable(interactionSource = src, indication = null) {
                                        if (!loadingMore) scope.launch {
                                            loadingMore = true
                                            fetch(rawFetched)
                                            loadingMore = false
                                        }
                                    }
                                    .padding(horizontal = Sp.x16, vertical = Sp.x8),
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun FilterRow(
    label: String,
    options: List<String>,
    selected: Int,
    onPick: (Int) -> Unit,
) {
    if (options.isEmpty()) return
    Row(
        Modifier
            .fillMaxWidth()
            .horizontalScroll(rememberScrollState())
            .padding(horizontal = Sp.x16, vertical = Sp.x4),
        horizontalArrangement = Arrangement.spacedBy(Sp.x6),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = label,
            color = Lp.colors.accent,
            fontSize = 13.sp,
            fontWeight = FontWeight.Bold,
            modifier = Modifier
                .clip(RoundedCornerShape(LpRadius.pill))
                .background(Lp.colors.s3)
                .padding(horizontal = Sp.x10, vertical = Sp.x6),
        )
        options.forEachIndexed { i, opt ->
            val isSel = i == selected
            val src = remember(opt, i) { MutableInteractionSource() }
            Text(
                text = opt,
                color = if (isSel) Lp.colors.accent else Lp.colors.fg,
                fontSize = 13.sp,
                fontWeight = if (isSel) FontWeight.Bold else FontWeight.Normal,
                modifier = Modifier
                    .lpPressScale(src)
                    .clip(RoundedCornerShape(LpRadius.pill))
                    .then(if (isSel) Modifier.background(Lp.colors.s3) else Modifier)
                    .clickable(interactionSource = src, indication = null) { onPick(i) }
                    .padding(horizontal = Sp.x10, vertical = Sp.x6),
            )
        }
    }
}

@Composable
private fun BrowseGridSkeleton() {
    val cols = rememberPosterColumns()
    Column(
        Modifier.fillMaxWidth().padding(horizontal = Sp.x16, vertical = Sp.x8),
        verticalArrangement = Arrangement.spacedBy(Sp.x12),
    ) {
        repeat(3) {
            Row(horizontalArrangement = Arrangement.spacedBy(Sp.x10)) {
                repeat(cols) {
                    Column(Modifier.weight(1f)) {
                        Skeleton(Modifier.fillMaxWidth().aspectRatio(2f / 3f), corner = LpRadius.card)
                        Spacer(Modifier.height(Sp.x6))
                        Skeleton(Modifier.fillMaxWidth(0.75f).height(12.dp), corner = LpRadius.tag)
                    }
                }
            }
        }
    }
}
