package io.github.nixiesterling.drahtzieher.data

import io.github.nixiesterling.drahtzieher.core.mobile.Mobile

/** How routes and app rules refer to the tunnel [name]. */
fun tunnelTarget(name: String) = "${Mobile.ActionTunnel}:$name"

/** The name of the tunnel that a target refers to, or null for all others. */
fun tunnelOf(target: String): String? =
    target.removePrefix("${Mobile.ActionTunnel}:").takeIf { it != target }
