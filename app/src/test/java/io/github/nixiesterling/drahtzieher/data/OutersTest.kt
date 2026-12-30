package io.github.nixiesterling.drahtzieher.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class OutersTest {
    private val outers = mapOf("a" to "b", "b" to "c", "x" to "y", "y" to "x")

    @Test
    fun findsAllCarriers() {
        assertEquals(listOf("b", "c"), carriers("a", outers::get).toList())
        assertEquals(emptySet<String>(), carriers("c", outers::get))
        assertEquals(setOf("x", "y"), carriers("x", outers::get))
    }

    @Test
    fun detectsCircles() {
        assertTrue(isCircle("c", "a", null, outers::get))
        assertTrue(isCircle("a", "a", null, outers::get))
        // After a rename, the others still refer to the old name.
        assertTrue(isCircle("new", "a", "c", outers::get))
        assertFalse(isCircle("d", "a", null, outers::get))
        assertFalse(isCircle("a", null, "a", outers::get))
    }
}
