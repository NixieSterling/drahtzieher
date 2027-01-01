package io.github.nixiesterling.drahtzieher.ui

import android.text.format.DateFormat
import android.text.format.DateUtils
import android.text.format.Formatter
import androidx.compose.foundation.Image
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import io.github.nixiesterling.drahtzieher.R
import io.github.nixiesterling.drahtzieher.core.mobile.Mobile
import io.github.nixiesterling.drahtzieher.data.AppDirectory
import io.github.nixiesterling.drahtzieher.data.FilterSettings
import io.github.nixiesterling.drahtzieher.data.LiveConnection
import io.github.nixiesterling.drahtzieher.data.Route
import io.github.nixiesterling.drahtzieher.data.RouteStore
import io.github.nixiesterling.drahtzieher.data.Tunnel
import io.github.nixiesterling.drahtzieher.data.TunnelStore
import io.github.nixiesterling.drahtzieher.data.address
import io.github.nixiesterling.drahtzieher.data.liveConnections
import io.github.nixiesterling.drahtzieher.data.tunnelTarget
import io.github.nixiesterling.drahtzieher.vpn.DnsFilter
import io.github.nixiesterling.drahtzieher.vpn.VpnState
import java.util.Date
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext

/** Shows which app talks to whom. */
@Composable
fun LiveScreen(modifier: Modifier = Modifier) {
    val vpn by VpnState.current.collectAsState()
    var search by rememberSaveable { mutableStateOf("") }
    var openOnly by rememberSaveable { mutableStateOf(false) }
    var showDns by rememberSaveable { mutableStateOf(false) }
    var blockedOnly by rememberSaveable { mutableStateOf(false) }

    Column(modifier.imePadding()) {
        Column(
            Modifier.padding(start = 24.dp, end = 24.dp, top = 24.dp, bottom = 8.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Text(stringResource(R.string.live_title), style = MaterialTheme.typography.headlineMedium)
            OutlinedTextField(
                value = search,
                onValueChange = { search = it },
                modifier = Modifier.fillMaxWidth(),
                label = { Text(stringResource(R.string.live_search)) },
                singleLine = true,
            )
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                FilterChip(
                    selected = openOnly,
                    onClick = { openOnly = !openOnly },
                    label = { Text(stringResource(R.string.live_open_only)) },
                )
                FilterChip(
                    selected = showDns,
                    onClick = { showDns = !showDns },
                    label = { Text(stringResource(R.string.live_show_dns)) },
                )
                FilterChip(
                    selected = blockedOnly,
                    onClick = { blockedOnly = !blockedOnly },
                    label = { Text(stringResource(R.string.live_blocked_only)) },
                )
            }
        }
        when (val state = vpn) {
            is VpnState.On -> key(state) {
                Connections(state) {
                    it.matches(search) && (showDns || blockedOnly || !it.isDns) &&
                        (!blockedOnly || it.isBlocked) && (!openOnly || it.state <= Mobile.StateOpen)
                }
            }
            else -> Hint(stringResource(R.string.live_needs_vpn))
        }
    }
}

@Composable
private fun Connections(state: VpnState.On, filter: (LiveConnection) -> Boolean) {
    val context = LocalContext.current
    val apps = remember { AppDirectory(context) }
    val list = rememberLazyListState()
    var all by remember { mutableStateOf(emptyList<LiveConnection>()) }
    var expanded by rememberSaveable { mutableStateOf<Long?>(null) }

    var routing by remember { mutableStateOf<LiveConnection?>(null) }
    var ruling by remember { mutableStateOf<LiveConnection?>(null) }

    LaunchedEffect(state) {
        while (true) {
            val latest = withContext(Dispatchers.Default) { state.engine.liveConnections(apps) }
            // At the top, new connections push the others down. Further below, the
            // list stands still so that it can be read.
            if (list.firstVisibleItemIndex == 0 && !list.isScrollInProgress) list.requestScrollToItem(0)
            all = latest
            delay(1000)
        }
    }

    val shown = all.filter(filter)
    if (shown.isEmpty()) Hint(stringResource(R.string.live_empty))
    LazyColumn(state = list) {
        items(shown, key = { it.id }) { connection ->
            Item(
                connection = connection,
                expanded = expanded == connection.id,
                onRoute = { routing = connection },
                onAppRule = { ruling = connection },
                onClick = { expanded = if (expanded == connection.id) null else connection.id },
            )
            HorizontalDivider()
        }
    }

    routing?.let { connection -> RouteFor(connection) { routing = null } }
    ruling?.let { connection ->
        AppRuleDialog(connection.uid, appName(connection), connection.app.packages) { ruling = null }
    }
}

/** Opens the editor with a route for the address of [connection]. */
@Composable
private fun RouteFor(connection: LiveConnection, onClose: () -> Unit) {
    val context = LocalContext.current
    val store = remember { RouteStore(context) }
    // Reading the tunnels takes a moment because of the encryption.
    val tunnels by produceState<List<Tunnel>?>(null) {
        value = withContext(Dispatchers.Default) { TunnelStore(context).list() }
    }
    val route = remember {
        val target = if (connection.tunnel.isEmpty()) Mobile.ActionDirect else tunnelTarget(connection.tunnel)
        store.routes.find { it.networks == connection.ip } ?: Route(0, connection.domain.take(40), connection.ip, target)
    }

    fun changed() {
        onClose()
        VpnState.applyRules(context)
    }
    RouteEditor(
        route = route,
        tunnels = tunnels ?: return,
        onSave = {
            store.save(it)
            changed()
        },
        onDelete = {
            store.delete(route.id)
            changed()
        },
        onClose = onClose,
    )
}

@Composable
private fun Item(
    connection: LiveConnection,
    expanded: Boolean,
    onRoute: () -> Unit,
    onAppRule: () -> Unit,
    onClick: () -> Unit,
) {
    val context = LocalContext.current
    Column(Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 24.dp, vertical = 12.dp)) {
        Row(horizontalArrangement = Arrangement.spacedBy(16.dp), verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.size(32.dp)) {
                connection.app.icon?.let {
                    Image(remember(it) { it.asImageBitmap() }, contentDescription = null, Modifier.size(32.dp))
                }
            }
            Column(Modifier.weight(1f)) {
                Text(
                    connection.domain.ifEmpty { address(connection.ip, connection.port) },
                    maxLines = 1,
                    overflow = TextOverflow.MiddleEllipsis,
                )
                Text(
                    "${appName(connection)} · ${stateText(connection)}",
                    color = if (connection.state == Mobile.StateFailed) MaterialTheme.colorScheme.error
                    else MaterialTheme.colorScheme.onSurfaceVariant,
                    style = MaterialTheme.typography.bodySmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Text(
                "↑ ${Formatter.formatShortFileSize(context, connection.sent)}\n" +
                    "↓ ${Formatter.formatShortFileSize(context, connection.received)}",
                style = MaterialTheme.typography.bodySmall,
            )
        }
        if (expanded) {
            Details(connection)
            FlowRow(Modifier.padding(start = 36.dp)) {
                if (!connection.isDns) TextButton(onClick = onRoute) { Text(stringResource(R.string.live_add_route)) }
                if (connection.app.packages.isNotEmpty()) {
                    TextButton(onClick = onAppRule) { Text(stringResource(R.string.live_app_rule)) }
                }
                DomainButton(connection)
            }
        }
    }
}

/** Makes an exception for a blocked domain, or blocks it. */
@Composable
private fun DomainButton(connection: LiveConnection) {
    val context = LocalContext.current
    val settings = remember(connection.id) { FilterSettings(context) }
    if (connection.domain.isEmpty() || !settings.enabled) return
    // The list of connections still shows what happened before the change.
    var changed by remember(connection.id) { mutableStateOf(false) }
    val block = connection.list.isEmpty()
    TextButton(
        enabled = !changed,
        onClick = {
            if (block) settings.block(connection.domain) else settings.allow(connection.domain)
            changed = true
            DnsFilter.changed(context)
        },
    ) { Text(stringResource(if (block) R.string.live_block_domain else R.string.live_allow_domain)) }
}

@Composable
private fun Details(connection: LiveConnection) {
    val context = LocalContext.current
    Column(Modifier.padding(start = 48.dp, top = 12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Counter(stringResource(R.string.live_protocol), connection.protocol)
        if (!connection.isDns) {
            Counter(stringResource(R.string.live_address), connection.ip)
            Counter(stringResource(R.string.live_port), connection.port.toString())
            Counter(stringResource(R.string.live_route), routeText(connection))
        }
        Counter(
            stringResource(R.string.live_started),
            DateFormat.getTimeFormat(context).format(Date(connection.started)),
        )
        if (connection.ended > 0) {
            Counter(
                stringResource(R.string.live_duration),
                DateUtils.formatElapsedTime((connection.ended - connection.started) / 1000),
            )
        }
        if (connection.list.isNotEmpty()) {
            Counter(
                stringResource(R.string.live_list),
                when (connection.list) {
                    Mobile.ListOwn -> stringResource(R.string.filter_own)
                    Mobile.ListFirefox -> stringResource(R.string.filter_firefox)
                    else -> connection.list
                },
            )
        }
        if (connection.error.isNotEmpty()) {
            Text(connection.error, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
        }
    }
}

@Composable
private fun Hint(text: String) {
    Text(text, Modifier.padding(24.dp), style = MaterialTheme.typography.bodyMedium)
}

@Composable
private fun appName(connection: LiveConnection) =
    connection.app.name ?: stringResource(R.string.live_unknown_app)

@Composable
private fun stateText(connection: LiveConnection) = stringResource(
    when (connection.state) {
        Mobile.StateConnecting -> R.string.live_connecting
        Mobile.StateOpen -> R.string.live_open
        Mobile.StateClosed -> if (connection.isDns) R.string.live_answered else R.string.live_closed
        else -> if (connection.isBlocked) R.string.live_blocked else R.string.live_failed
    },
)

@Composable
private fun routeText(connection: LiveConnection) = connection.tunnel.ifEmpty { null } ?: stringResource(
    when (connection.route) {
        Mobile.RouteBlocked -> R.string.live_blocked
        else -> R.string.live_route_direct
    },
)
