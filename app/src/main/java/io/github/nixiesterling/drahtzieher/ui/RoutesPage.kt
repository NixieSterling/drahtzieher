package io.github.nixiesterling.drahtzieher.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.nixiesterling.drahtzieher.R
import io.github.nixiesterling.drahtzieher.core.mobile.Explanation
import io.github.nixiesterling.drahtzieher.core.mobile.Mobile
import io.github.nixiesterling.drahtzieher.core.mobile.Rules
import io.github.nixiesterling.drahtzieher.core.mobile.Setup
import io.github.nixiesterling.drahtzieher.data.Route
import io.github.nixiesterling.drahtzieher.data.RouteStore
import io.github.nixiesterling.drahtzieher.data.RuleStore
import io.github.nixiesterling.drahtzieher.data.Tunnel
import io.github.nixiesterling.drahtzieher.data.TunnelStore
import io.github.nixiesterling.drahtzieher.data.tunnelOf
import io.github.nixiesterling.drahtzieher.vpn.VpnState
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** Everything the page needs, read in the background because of the encryption. */
private class RoutingData(
    val routes: List<Route>,
    val tunnels: List<Tunnel>,
    val selected: String?,
    val setup: Setup,
    val rules: Rules,
)

/** The routing table: which networks and domains go through which tunnel. */
@Composable
internal fun RoutesPage() {
    val context = LocalContext.current
    val resources = LocalResources.current
    val store = remember { RouteStore(context) }
    val tunnelStore = remember { TunnelStore(context) }
    var version by remember { mutableIntStateOf(0) }
    val data by produceState<RoutingData?>(null, version) {
        value = withContext(Dispatchers.Default) {
            val tunnels = tunnelStore.list()
            RoutingData(
                routes = store.routes,
                tunnels = tunnels,
                selected = tunnelStore.selected,
                setup = tunnelStore.setup(tunnels.map { it.name }),
                rules = RuleStore(context).toCore(),
            )
        }
    }
    var editing by remember { mutableStateOf<Route?>(null) }
    var error by remember { mutableStateOf<String?>(null) }

    fun changed() {
        version++
        VpnState.applyRules(context)
    }

    fun allow(tunnel: String, networks: String) {
        error = runCatching {
            tunnelStore.save(tunnel, Mobile.allowNetworks(tunnelStore.config(tunnel), networks), tunnel)
            VpnState.tunnelChanged(context, tunnel)
        }.exceptionOrNull()?.let { resources.getString(R.string.tunnel_save_failed, it.message) }
        version++
    }

    LazyColumn(Modifier.imePadding()) {
        item {
            Column(
                Modifier.padding(horizontal = 24.dp, vertical = 16.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(stringResource(R.string.routes_hint), style = MaterialTheme.typography.bodySmall)
                data?.let { AddressCheck(it.setup, it.rules) }
                Button(onClick = { editing = Route(0, "", "", Mobile.ActionDirect) }) {
                    Text(stringResource(R.string.routes_add))
                }
                error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            }
            HorizontalDivider()
        }
        val current = data ?: return@LazyColumn
        items(current.routes, key = { it.id }) { route ->
            RouteRow(
                route = route,
                tunnels = current.tunnels,
                onToggle = {
                    store.save(route.copy(enabled = it))
                    changed()
                },
                onAllow = ::allow,
                onClick = { editing = route },
            )
            HorizontalDivider()
        }
        item {
            Column(Modifier.padding(horizontal = 24.dp, vertical = 12.dp)) {
                Text(stringResource(R.string.routes_rest))
                Text(
                    stringResource(
                        R.string.routes_rest_detail,
                        current.selected ?: stringResource(R.string.action_direct),
                    ),
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    style = MaterialTheme.typography.bodySmall,
                )
            }
        }
    }

    editing?.let { route ->
        RouteEditor(
            route = route,
            tunnels = data?.tunnels.orEmpty(),
            onSave = {
                store.save(it)
                editing = null
                changed()
            },
            onDelete = {
                store.delete(route.id)
                editing = null
                changed()
            },
            onClose = { editing = null },
        )
    }
}

/** Answers where an address or domain goes, so nobody has to work it out from the table. */
@Composable
private fun AddressCheck(setup: Setup, rules: Rules) {
    var address by rememberSaveable { mutableStateOf("") }
    OutlinedTextField(
        value = address,
        onValueChange = { address = it },
        modifier = Modifier.fillMaxWidth(),
        label = { Text(stringResource(R.string.check_label)) },
        singleLine = true,
        supportingText = if (address.isBlank()) null else {
            {
                val result = remember(setup, rules, address) {
                    runCatching { setup.explain(rules, address.trim()) }.getOrNull()
                }
                Text(if (result == null) stringResource(R.string.check_invalid) else explain(result))
            }
        },
    )
}

@Composable
private fun explain(result: Explanation): String {
    if (result.route.isEmpty()) return stringResource(R.string.check_no_domain)
    val way = when (result.route) {
        Mobile.RouteTunnel -> stringResource(R.string.check_tunnel, result.tunnel)
        Mobile.RouteDirect -> stringResource(R.string.check_direct)
        else -> stringResource(R.string.check_blocked, result.reason)
    }
    return if (result.rule.isEmpty()) stringResource(R.string.check_by_default, way)
    else stringResource(R.string.check_by_route, way, result.rule)
}

@Composable
private fun RouteRow(
    route: Route,
    tunnels: List<Tunnel>,
    onToggle: (Boolean) -> Unit,
    onAllow: (tunnel: String, networks: String) -> Unit,
    onClick: () -> Unit,
) {
    val tunnelName = tunnelOf(route.target)
    val tunnel = tunnels.find { it.name == tunnelName }
    val missing = remember(route, tunnel) { tunnel?.info?.missing(route.networks).orEmpty() }
    Column(Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 24.dp, vertical = 12.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(16.dp), verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text(route.title, maxLines = 1, overflow = TextOverflow.Ellipsis)
                val networks = when {
                    route.count > 1 -> pluralStringResource(R.plurals.networks, route.count, route.count)
                    route.name.isEmpty() -> "" // already the title
                    else -> route.networks
                }
                Text(
                    "$networks → ${targetName(route.target)}".trim(),
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    style = MaterialTheme.typography.bodySmall,
                )
            }
            Switch(checked = route.enabled, onCheckedChange = onToggle)
        }
        if (route.enabled && tunnelName != null && tunnel?.info == null) {
            Warning(stringResource(R.string.route_tunnel_missing, tunnelName))
        } else if (route.enabled && missing.isNotEmpty() && tunnelName != null) {
            Warning(stringResource(R.string.route_not_allowed, tunnelName))
            TextButton(onClick = { onAllow(tunnelName, missing) }) { Text(stringResource(R.string.route_allow)) }
        }
        if (route.enabled && tunnelName != null && remember(route, tunnel) { tunnel?.info?.limitsDomains(route.networks) == true }) {
            Warning(stringResource(R.string.route_limits_domains, tunnelName))
        }
    }
}

@Composable
private fun Warning(text: String) {
    Text(text, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
}
