package xyz.linplayer.app.ui.pages

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.unit.dp
import xyz.linplayer.app.data.AppState
import xyz.linplayer.app.data.Item
import xyz.linplayer.app.data.View
import xyz.linplayer.app.ui.components.NetImage
import xyz.linplayer.app.ui.components.Skeleton
import xyz.linplayer.app.ui.player.extractJavCode
import xyz.linplayer.app.ui.theme.Lp
import xyz.linplayer.app.ui.theme.LpRadius

/**
 * 媒体库合集封面:软件自己拼,不用 Emby 自动生成的库封面图。
 *
 * Emby 那张拼图是它挑前几部海报合成的单图:同番号多画质/同图多条目会重复,
 * 挑中无封面条目就拼进 NOW PRINTING 占位,客户端拿到的是成品图没法修。
 * 这里拿库内候选自己拼 4 张:跳过无封面,按番号、图片 tag、直连地址三重去重,
 * 候选多取补齐;实在不足 4 张就少拼,不拿重复图凑数。
 */
fun libraryCollageItems(items: List<Item>): List<Item> {
    val seenCodes = HashSet<String>()
    val seenImages = HashSet<String>()
    val out = ArrayList<Item>(4)
    for (item in items) {
        if (out.size >= 4) break
        // 无封面跳过:Emby 条目看 has_primary,UHD 等直连看 poster_url
        if (!item.hasPrimary && item.posterUrl.isNullOrBlank()) continue
        val code = extractJavCode(item.name)
            ?: item.name.replace("4K版", "").trim().lowercase()
        if (!seenCodes.add(code)) continue
        val imageKey = item.primaryImageTag ?: item.posterUrl
        if (!imageKey.isNullOrBlank() && !seenImages.add(imageKey)) continue
        out += item
    }
    return out
}

/**
 * 合集封面拼图。`items` 为 null 表示候选还在路上(画骨架);
 * 候选为空/全无封面时回落 Emby 库封面单图(UHD 合集直连海报也走这条)。
 */
@Composable
fun LibraryCover(app: AppState, view: View, items: List<Item>?, modifier: Modifier = Modifier) {
    val collage = remember(items) { items?.let { libraryCollageItems(it) } }
    Box(
        modifier
            .clip(RoundedCornerShape(LpRadius.card))
            .background(Lp.colors.s1),
    ) {
        when {
            collage == null -> Skeleton(Modifier.fillMaxSize(), LpRadius.card)
            collage.isEmpty() -> NetImage(
                url = app.viewImageUrl(view, 360),
                desc = view.name,
                m = Modifier.fillMaxSize(),
            )
            else -> Row(Modifier.fillMaxSize()) {
                collage.forEach { item ->
                    NetImage(
                        url = app.itemImageUrl(item, "Primary", 360),
                        desc = item.name,
                        m = Modifier.weight(1f).fillMaxHeight(),
                        corner = 0.dp,
                    )
                }
            }
        }
    }
}
