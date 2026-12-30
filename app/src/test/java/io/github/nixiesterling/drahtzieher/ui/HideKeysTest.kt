package io.github.nixiesterling.drahtzieher.ui

import org.junit.Assert.assertEquals
import org.junit.Test

class HideKeysTest {
    @Test
    fun hidesOnlySecretKeysAndKeepsTheLength() {
        val config = "[Interface]\nprivatekey = abc=\n[Peer]\nPublicKey = def=\n  PresharedKey=gh i\nPrivateKey =\nAllowedIPs = ::/0"
        val hidden = "[Interface]\nprivatekey = ••••\n[Peer]\nPublicKey = def=\n  PresharedKey=••••\nPrivateKey =\nAllowedIPs = ::/0"
        assertEquals(hidden, hideKeys(config))
        assertEquals(config.length, hidden.length)
    }
}
