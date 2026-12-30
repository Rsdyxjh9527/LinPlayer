package xyz.linplayer.app

import org.junit.Assert.assertEquals
import org.junit.Test
import xyz.linplayer.app.ui.player.ExternalCues

class ExternalCuesTest {
    @Test
    fun parseSrtAndVtt() {
        val srt = """
            1
            00:00:01,000 --> 00:00:03,500
            你好<i>世界</i>

            2
            00:01:02.250 --> 00:01:04.000
            第二句
            两行
        """.trimIndent()
        val cues = ExternalCues.parse(srt)
        assertEquals(2, cues.size)
        assertEquals(1000L, cues[0].startMs)
        assertEquals(3500L, cues[0].endMs)
        assertEquals("你好世界", cues[0].text)
        assertEquals(62250L, cues[1].startMs)
        assertEquals("第二句\n两行", cues[1].text)
    }
}
