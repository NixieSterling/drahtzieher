package io.github.nixiesterling.drahtzieher.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class LiveConnectionTest {
    private val connection = LiveConnection(
        id = 1, protocol = "TCP", uid = 10001, app = AppInfo("Browser", null), domain = "example.com", ip = "2001:db8::1",
        port = 443, route = "direct", tunnel = "", state = 1, error = "", list = "", started = 0, ended = 0, sent = 0, received = 0,
    )

    @Test
    fun searchCoversAppDomainAndAddress() {
        for (text in listOf("", " ", "brow", "EXAMPLE", "2001:db8", ":443")) {
            assertTrue(text, connection.matches(text))
        }
        assertFalse(connection.matches("other"))
        assertFalse(connection.copy(app = AppInfo(null, null)).matches("browser"))
    }

    @Test
    fun ipv6AddressesGetBrackets() {
        assertEquals("[2001:db8::1]:443", address("2001:db8::1", 443))
        assertEquals("192.0.2.1:80", address("192.0.2.1", 80))
    }
}
