package io.github.nixiesterling.drahtzieher.data

import android.net.wifi.WifiInfo
import io.github.nixiesterling.drahtzieher.vpn.cleanWifiName
import io.github.nixiesterling.drahtzieher.vpn.wifiSecurity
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
    fun onlyKnownWifisSwitch() {
        val assignments = Assignments(mapOf("Home" to 2L))
        assertEquals(2, assignments.profileFor(Place.Wifi("Home", WifiSecurity.PROTECTED)))
        assertEquals(1, assignments.profileFor(Place.Wifi("home", WifiSecurity.PROTECTED)))
        // An unknown name must never count as a known network.
        assertEquals(1, assignments.profileFor(Place.Wifi(null, WifiSecurity.PROTECTED)))
        // Anyone can copy the name of an open Wi-Fi.
        assertEquals(1, assignments.profileFor(Place.Wifi("Home", WifiSecurity.UNPROTECTED)))
        assertEquals(1, assignments.profileFor(Place.Wifi("Home", WifiSecurity.UNKNOWN)))
        assertEquals(1, assignments.profileFor(Place.Mobile))
    }

    @Test
    fun onlySecureWifisAreProtected() {
        for (type in listOf(WifiInfo.SECURITY_TYPE_PSK, WifiInfo.SECURITY_TYPE_SAE, WifiInfo.SECURITY_TYPE_EAP)) {
            assertEquals(WifiSecurity.PROTECTED, wifiSecurity(type))
        }
        for (type in listOf(WifiInfo.SECURITY_TYPE_OPEN, WifiInfo.SECURITY_TYPE_OWE, WifiInfo.SECURITY_TYPE_WEP, 99)) {
            assertEquals(WifiSecurity.UNPROTECTED, wifiSecurity(type))
        }
        assertEquals(WifiSecurity.UNKNOWN, wifiSecurity(WifiInfo.SECURITY_TYPE_UNKNOWN))
    }

    @Test
    fun readsWifiNames() {
        assertEquals("My \"Wi-Fi\"", cleanWifiName("\"My \"Wi-Fi\"\""))
        assertNull(cleanWifiName("<unknown ssid>"))
        assertNull(cleanWifiName(null))
        assertNull(cleanWifiName("\"\""))
    }
}
