package xyz.linplayer.app

import org.junit.Assert.assertEquals
import org.junit.Test
import xyz.linplayer.app.ui.theme.landscapeColumnsForWidth
import xyz.linplayer.app.ui.theme.posterColumnsForWidth

class WindowSizeTest {
    @Test
    fun posterColumns() {
        assertEquals(3, posterColumnsForWidth(411))
        assertEquals(4, posterColumnsForWidth(600))
        assertEquals(4, posterColumnsForWidth(800))
        assertEquals(5, posterColumnsForWidth(840))
        assertEquals(5, posterColumnsForWidth(1024))
        assertEquals(6, posterColumnsForWidth(1280))
    }

    @Test
    fun landscapeColumns() {
        assertEquals(2, landscapeColumnsForWidth(411))
        assertEquals(3, landscapeColumnsForWidth(600))
        assertEquals(3, landscapeColumnsForWidth(800))
        assertEquals(4, landscapeColumnsForWidth(1024))
    }
}
