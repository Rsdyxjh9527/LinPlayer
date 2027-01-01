package xyz.linplayer.app.ui.theme

import androidx.compose.runtime.Composable
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

/**
 * 平板适配的统一宽度判断：同一 APK 按窗口宽度自适应，不另建模块。
 *
 * sw（smallestScreenWidthDp）>= 600dp 视为平板（折叠屏展开、大屏手机横屏
 * 也会进平板布局，这是预期行为）。列数按当前窗口宽度算，海报宽度与手机
 * 保持相近：手机 3 列，平板竖屏 4 列，横屏 5–6 列。
 */
@Composable
fun rememberIsTablet(): Boolean =
    LocalConfiguration.current.smallestScreenWidthDp >= 600

/** 当前窗口宽度（dp），分屏/旋转时随配置变化重组。 */
@Composable
fun rememberWindowWidthDp(): Int = LocalConfiguration.current.screenWidthDp

/** 竖版海报网格列数。 */
fun posterColumnsForWidth(widthDp: Int): Int = when {
    widthDp >= 1100 -> 6
    widthDp >= 840 -> 5
    widthDp >= 600 -> 4
    else -> 3
}

/** 横版卡片（媒体库合集、服务器）网格列数。 */
fun landscapeColumnsForWidth(widthDp: Int): Int = when {
    widthDp >= 900 -> 4
    widthDp >= 600 -> 3
    else -> 2
}

@Composable
fun rememberPosterColumns(): Int = posterColumnsForWidth(rememberWindowWidthDp())

@Composable
fun rememberLandscapeColumns(): Int = landscapeColumnsForWidth(rememberWindowWidthDp())

/**
 * 限宽居中时的左右留白：内容最宽 [maxContentDp]，超出部分两侧均分。
 * 手机上恒为 0，不影响现有布局。
 */
@Composable
fun rememberContentSidePadding(maxContentDp: Int = 840): Dp {
    val w = rememberWindowWidthDp()
    return ((w - maxContentDp) / 2).coerceAtLeast(0).dp
}
