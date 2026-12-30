package io.github.nixiesterling.drahtzieher.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class RouteStoreTest {
    @Test
    fun routesSurviveStorage() {
        val routes = listOf(
            Route(1, "Office", "10.0.0.0/8,2001:db8::/32", "tunnel:My server (1)"),
            Route(7, "", "192.0.2.1", "block", enabled = false),
        )
        assertEquals(routes, decodeRoutes(encodeRoutes(routes)))
        assertEquals(emptyList<Route>(), decodeRoutes(""))
    }

    @Test
    fun namesCannotBreakTheFormat() {
        val route = Route(1, "a\tb\nc", "192.0.2.1", "direct")
        assertEquals(listOf(route.copy(name = "a b c")), decodeRoutes(encodeRoutes(listOf(route))))
    }

    @Test
    fun tunnelTargets() {
        assertEquals("Home", tunnelOf(tunnelTarget("Home")))
        for (other in listOf("tunnel", "direct", "block")) assertNull(tunnelOf(other))
    }
}
