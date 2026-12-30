package io.github.nixiesterling.drahtzieher.ui

import org.junit.Assert.assertEquals
import org.junit.Test

class ParentDomainsTest {
    @Test
    fun stopsBeforeTheTopLevel() {
        assertEquals(listOf("www.example.com", "example.com"), parentDomains("cdn.www.example.com"))
        assertEquals(emptyList<String>(), parentDomains("example.com"))
        assertEquals(emptyList<String>(), parentDomains(".lan"))
    }
}
