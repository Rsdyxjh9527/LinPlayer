package xyz.linplayer.app.ui.pages

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.windowInsetsTopHeight
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import xyz.linplayer.app.data.AppState
import xyz.linplayer.app.data.ToastKind
import xyz.linplayer.app.data.dbl
import xyz.linplayer.app.data.obj
import xyz.linplayer.app.data.str
import xyz.linplayer.app.ui.components.lpGlass
import xyz.linplayer.app.ui.theme.Lp
import xyz.linplayer.app.ui.theme.Sp

/**
 * 新增视频入库任务的全局状态:底部弹窗与顶部进度横幅共用同一份,
 * 轮询挂在 app.bg(进程寿命)上,关掉弹窗/切页面都不停,
 * 直到入库完成/失败才消失并弹短提示。点顶部横幅可重开底部详情弹窗。
 */
enum class AddTaskPhase { Working, Done, Failed }

/** 弹窗内页签:新增视频(填链接)/ 入库(任务详情)。 */
enum class AddSheetTab { Add, Ingest }

data class AddTaskState(
    val phase: AddTaskPhase,
    val statusLine: String,
    /** 0..1 下载进度;入库刮削阶段服务器不给百分比,为 null(不确定动画条)。 */
    val progress: Float? = null,
    /** 保存路径(115 日产系下),入库页详情展示。 */
    val savePath: String = "",
)

object AddVideoTask {
    private val _state = MutableStateFlow<AddTaskState?>(null)
    val state: StateFlow<AddTaskState?> = _state.asStateFlow()

    private val _sheetVisible = MutableStateFlow(false)
    val sheetVisible: StateFlow<Boolean> = _sheetVisible.asStateFlow()

    private val _sheetTab = MutableStateFlow(AddSheetTab.Add)
    val sheetTab: StateFlow<AddSheetTab> = _sheetTab.asStateFlow()

    private var pollJob: Job? = null

    fun openSheet(tab: AddSheetTab = AddSheetTab.Add) {
        _sheetTab.value = tab
        _sheetVisible.value = true
    }

    fun selectTab(tab: AddSheetTab) {
        _sheetTab.value = tab
    }

    fun closeSheet() {
        _sheetVisible.value = false
        // 已结束的任务关掉详情就清掉,下次打开是新的编辑页
        if (_state.value?.phase != AddTaskPhase.Working) _state.value = null
    }

    fun clear() {
        pollJob?.cancel()
        pollJob = null
        _state.value = null
    }

    /** 提交成功拿到 job 后调用:开始轮询(5 秒一次、上限约 10 分钟)。 */
    fun start(app: AppState, job: String, initialLine: String, savePath: String = "") {
        pollJob?.cancel()
        _state.value = AddTaskState(AddTaskPhase.Working, initialLine, savePath = savePath)
        pollJob = app.bg.launch {
            var misses = 0
            repeat(120) {
                delay(5_000)
                val res = runCatching { app.call("library.addVideoStatus", args("job" to job)) }
                    .getOrNull()?.obj()
                if (res == null) {
                    if (++misses >= 3) {
                        _state.value = AddTaskState(
                            AddTaskPhase.Working,
                            "暂时查不到进度,还在重试…(任务在服务器继续处理)",
                            _state.value?.progress,
                            savePath,
                        )
                    }
                    return@repeat
                }
                misses = 0
                val msg = res.str("message").orEmpty()
                when (res.str("status")) {
                    "downloading" -> {
                        val p = res.dbl("progress")
                        val frac = p?.let { if (it <= 1.0) it else it / 100.0 }
                            ?.toFloat()?.coerceIn(0f, 1f)
                        val pct = frac?.let { " ${(it * 100).toInt()}%" }.orEmpty()
                        _state.value = AddTaskState(
                            AddTaskPhase.Working,
                            "下载中$pct" + if (msg.isNotBlank()) " · $msg" else "",
                            frac,
                            savePath,
                        )
                    }
                    "ingesting" -> _state.value = AddTaskState(
                        AddTaskPhase.Working,
                        "入库中(刮削整理)" + if (msg.isNotBlank()) " · $msg" else "",
                        savePath = savePath,
                    )
                    "done" -> {
                        _state.value = AddTaskState(
                            AddTaskPhase.Done,
                            (if (msg.isNotBlank()) "$msg。" else "") + "已入库,刷新首页即可看到。",
                            1f,
                            savePath,
                        )
                        app.toast("新增视频已入库,刷新首页即可看到", ToastKind.Ok)
                        if (!_sheetVisible.value) _state.value = null
                        return@launch
                    }
                    "failed" -> {
                        val line = if (msg.isNotBlank()) msg else "处理失败,请换个链接重试"
                        _state.value = AddTaskState(AddTaskPhase.Failed, line, savePath = savePath)
                        app.toast("新增视频入库失败:$line", ToastKind.Error)
                        if (!_sheetVisible.value) _state.value = null
                        return@launch
                    }
                    else -> if (msg.isNotBlank()) {
                        _state.value = AddTaskState(
                            AddTaskPhase.Working, msg, _state.value?.progress, savePath,
                        )
                    }
                }
            }
            if (_state.value?.phase == AddTaskPhase.Working) {
                _state.value = AddTaskState(
                    AddTaskPhase.Working,
                    "还在处理中(已等约 10 分钟),可先关闭,稍后刷新首页查看是否入库。",
                    _state.value?.progress,
                    savePath,
                )
            }
        }
    }
}

/** 根部挂载:底部详情弹窗 + 顶部进度横幅(弹窗关着且任务进行中时显示)。 */
@Composable
fun AddVideoHost() {
    val sheetVisible by AddVideoTask.sheetVisible.collectAsStateWithLifecycle()
    val task by AddVideoTask.state.collectAsStateWithLifecycle()
    val c = Lp.colors

    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
        AnimatedVisibility(
            visible = task?.phase == AddTaskPhase.Working && !sheetVisible,
            enter = slideInVertically { -it } + fadeIn(),
            exit = slideOutVertically { -it } + fadeOut(),
        ) {
            val t = task
            Column(
                Modifier
                    .fillMaxWidth()
                    .padding(horizontal = Sp.x16)
                    .clickable { AddVideoTask.openSheet(AddSheetTab.Ingest) },
            ) {
                Spacer(Modifier.windowInsetsTopHeight(WindowInsets.statusBars))
                Spacer(Modifier.height(Sp.x8))
                Column(
                    Modifier
                        .fillMaxWidth()
                        .lpGlass(shape = RoundedCornerShape(16.dp), alpha = 0.92f, border = true)
                        .padding(horizontal = Sp.x16, vertical = Sp.x12),
                ) {
                    Text(
                        "新增视频入库中",
                        color = c.fg,
                        fontSize = 14.sp,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Spacer(Modifier.height(Sp.x4))
                    Text(t?.statusLine.orEmpty(), color = c.fg2, fontSize = 12.sp, maxLines = 2)
                    Spacer(Modifier.height(Sp.x8))
                    val p = t?.progress
                    if (p != null) {
                        LinearProgressIndicator(
                            progress = { p },
                            modifier = Modifier.fillMaxWidth().height(3.dp)
                                .clip(RoundedCornerShape(2.dp)),
                            color = c.gold,
                            trackColor = c.s3,
                        )
                    } else {
                        LinearProgressIndicator(
                            modifier = Modifier.fillMaxWidth().height(3.dp)
                                .clip(RoundedCornerShape(2.dp)),
                            color = c.gold,
                            trackColor = c.s3,
                        )
                    }
                }
            }
        }
    }
    if (sheetVisible) {
        AddVideoSheet(onDismiss = { AddVideoTask.closeSheet() })
    }
}
