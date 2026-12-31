package xyz.linplayer.app.ui.pages

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import xyz.linplayer.app.data.UiPrefs
import xyz.linplayer.app.ui.theme.Sp

// ---------------------------------------------------------------- 截屏

@Composable
internal fun ShotPanel() {
    val ctx = LocalContext.current
    val p = UiPrefs
    var pickTimeCorner by remember { mutableStateOf(false) }
    var pickLogoCorner by remember { mutableStateOf(false) }

    Column {
        GroupLabel("水印叠加")
        SettingsGroup(Modifier.padding(horizontal = Sp.x16)) {
            SettingsRow(
                label = "叠加系统时间",
                switch = p.shotTime.value,
                onSwitch = { v -> p.setShotFlag(ctx, UiPrefs.K_SHOT_TIME, v) },
            )
            if (p.shotTime.value) {
                InsetHairline()
                SettingsRow(
                    label = "时间位置",
                    value = cornerLabel(p.shotTimePos.value),
                    arrow = true,
                    onClick = { pickTimeCorner = true },
                )
            }
            InsetHairline()
            SettingsRow(
                label = "叠加条目艺术字",
                sub = "片名 Logo 图，无 Logo 时不叠加",
                switch = p.shotLogo.value,
                onSwitch = { v -> p.setShotFlag(ctx, UiPrefs.K_SHOT_LOGO, v) },
            )
            if (p.shotLogo.value) {
                InsetHairline()
                SettingsRow(
                    label = "艺术字位置",
                    value = cornerLabel(p.shotLogoPos.value),
                    arrow = true,
                    onClick = { pickLogoCorner = true },
                )
            }
        }

        GroupLabel("保存")
        SettingsGroup(Modifier.padding(horizontal = Sp.x16)) {
            SettingsRow(
                label = "保存位置",
                sub = "Pictures/LinPlayer（Android 9 及以下落到应用目录）",
                arrow = false,
            )
        }
    }

    if (pickTimeCorner) {
        OptionPickerSheet(
            title = "时间位置",
            options = CORNER_LABELS,
            current = cornerLabel(p.shotTimePos.value),
            onDismiss = { pickTimeCorner = false },
            onPick = { v -> p.setShotPos(ctx, UiPrefs.K_SHOT_TIME_POS, cornerCode(v)) },
        )
    }
    if (pickLogoCorner) {
        OptionPickerSheet(
            title = "艺术字位置",
            options = CORNER_LABELS,
            current = cornerLabel(p.shotLogoPos.value),
            onDismiss = { pickLogoCorner = false },
            onPick = { v -> p.setShotPos(ctx, UiPrefs.K_SHOT_LOGO_POS, cornerCode(v)) },
        )
    }
}

internal val CORNER_LABELS = listOf("左上", "右上", "左下", "右下")

internal fun cornerLabel(code: String) = when (code) {
    "tr" -> "右上"
    "bl" -> "左下"
    "br" -> "右下"
    else -> "左上"
}

internal fun cornerCode(label: String) = when (label) {
    "右上" -> "tr"
    "左下" -> "bl"
    "右下" -> "br"
    else -> "tl"
}

