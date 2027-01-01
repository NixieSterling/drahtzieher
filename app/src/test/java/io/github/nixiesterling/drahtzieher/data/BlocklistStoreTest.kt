package io.github.nixiesterling.drahtzieher.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class BlocklistStoreTest {
    private val day = 24 * 60 * 60 * 1000L
    private val now = 1_000 * day

    @Test
    fun updatesOncePerDay() {
        for ((checked, due) in listOf(0L to true, now - day to true, now - day + 1 to false, now to false, now + 1 to true)) {
            assertEquals("$checked", due, updateIsDue(UpdateMode.ALWAYS, metered = true, checked, now))
        }
    }

    @Test
    fun respectsTheModeEvenForMissingLists() {
        assertTrue(updateIsDue(UpdateMode.UNMETERED, metered = false, 0, now))
        assertFalse(updateIsDue(UpdateMode.UNMETERED, metered = true, 0, now))
        assertFalse(updateIsDue(UpdateMode.NEVER, metered = false, 0, now))
    }

    @Test
    fun customListsHaveSafeFileNames() {
        val source = customSource("https://example.com/../list?a=b")
        assertTrue(source.id, source.id.matches(Regex("custom-[0-9a-f]{32}")))
        assertEquals(source, customSource(source.url))
        assertNotEquals(source.id, customSource("https://example.com/list").id)
    }
}
