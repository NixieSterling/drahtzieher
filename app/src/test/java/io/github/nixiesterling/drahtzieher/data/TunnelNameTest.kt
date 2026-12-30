package io.github.nixiesterling.drahtzieher.data

import org.junit.Assert.assertEquals
import org.junit.Test

class TunnelNameTest {
    @Test
    fun removesExtensionAndUnsafeCharacters() {
        assertEquals("home", tunnelName("home.conf"))
        assertEquals("My-server-1", tunnelName("My server (1).conf"))
        assertEquals("etc-passwd", tunnelName("../../etc/passwd"))
        assertEquals("tunnel", tunnelName(".."))
    }
}
