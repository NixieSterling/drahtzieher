package io.github.nixiesterling.drahtzieher.data

import org.junit.Assert.assertEquals
import org.junit.Test

class TunnelNameTest {
    @Test
    fun removesExtensionAndUnsafeCharacters() {
        assertEquals("home", nameFromFile("home.conf"))
        assertEquals("My server (1)", nameFromFile(" My server (1).conf"))
        assertEquals("etc-passwd", tunnelName("../../etc/passwd"))
        assertEquals("a-b", tunnelName("a\n\\b"))
        assertEquals("tunnel", tunnelName(".."))
        assertEquals("tunnel", tunnelName(" / "))
    }

    @Test
    fun cleaningTwiceChangesNothing() {
        for (input in listOf("x".repeat(29) + "\uD83D\uDE00", "a.conf.conf", "x".repeat(29) + " y", "a .conf")) {
            val name = tunnelName(input)
            assertEquals(name, tunnelName(name))
        }
    }

    @Test
    fun suggestsHostOfServer() {
        assertEquals("vpn.example.com", nameFromEndpoint("vpn.example.com:51820"))
        assertEquals("192.0.2.1", nameFromEndpoint("192.0.2.1:51820, 192.0.2.2:51820"))
        assertEquals("2001:db8::1", nameFromEndpoint("[2001:db8::1]:51820"))
    }
}
