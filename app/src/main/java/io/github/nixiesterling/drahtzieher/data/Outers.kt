package io.github.nixiesterling.drahtzieher.data

/** The tunnels that carry [name], from the inside out. Each one appears only once. */
internal fun carriers(name: String, outerOf: (String) -> String?): Set<String> {
    val found = LinkedHashSet<String>()
    var outer = outerOf(name)
    while (outer != null && found.add(outer)) outer = outerOf(outer)
    return found
}

/**
 * Whether the tunnel [name] would run through itself if [outer] carried it.
 * [original] is its name so far, which other tunnels may still refer to.
 */
internal fun isCircle(name: String, outer: String?, original: String?, outerOf: (String) -> String?): Boolean {
    if (outer == null) return false
    val chain = setOf(outer) + carriers(outer, outerOf)
    return name in chain || original != null && original in chain
}
