package io.github.nixiesterling.drahtzieher.data

import io.github.nixiesterling.drahtzieher.vpn.cleanWifiName
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class ProfileStoreTest {
    @Test
    fun storesProfiles() {
        val profiles = listOf(Profile(1, ""), Profile(3, "On the road"))
        assertEquals(profiles, decodeProfiles(encodeProfiles(profiles)))
        assertEquals("a b", decodeProfiles(encodeProfiles(listOf(Profile(1, "a\n\tb")))).single().name)
    }

    @Test
    fun defaultProfileAlwaysExists() {
        assertEquals(listOf(Profile(1, "")), decodeProfiles(""))
        assertEquals(listOf(1L, 2L), decodeProfiles("2\tx").map { it.id })
        assertEquals("rules", profileFile("rules", 1))
        assertEquals("rules-2", profileFile("rules", 2))
    }

    @Test
    fun networkDecides() {
        val assignments = Assignments(mapOf("Home" to 2L), otherWifi = 3, mobile = 4)
        assertEquals(2, assignments.profileFor(Place.Wifi("Home")))
        assertEquals(3, assignments.profileFor(Place.Wifi("home")))
        // An unknown name must never count as a known network.
        assertEquals(3, assignments.profileFor(Place.Wifi(null)))
        assertEquals(4, assignments.profileFor(Place.Mobile))
    }

    @Test
    fun readsWifiNames() {
        assertEquals("My \"Wi-Fi\"", cleanWifiName("\"My \"Wi-Fi\"\""))
        assertNull(cleanWifiName("<unknown ssid>"))
        assertNull(cleanWifiName(null))
        assertNull(cleanWifiName("\"\""))
    }
}
