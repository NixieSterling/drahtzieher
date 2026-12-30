package io.github.nixiesterling.drahtzieher.ui

import android.content.Context
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts.OpenDocument
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AssistChip
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import io.github.nixiesterling.drahtzieher.R
import io.github.nixiesterling.drahtzieher.core.mobile.Mobile
import io.github.nixiesterling.drahtzieher.data.Route
import io.github.nixiesterling.drahtzieher.data.Tunnel
import io.github.nixiesterling.drahtzieher.data.tunnelTarget

// 10/8, 172.16/12 and 192.168/16 are for home and company networks, fc00::/7 is the same for IPv6.
private const val PRIVATE_NETWORKS = "10.0.0.0/8\n172.16.0.0/12\n192.168.0.0/16\nfc00::/7"
private const val MAX_LIST_SIZE = 1024 * 1024

/** Edits one route on the whole screen. Its networks and domains can be typed, pasted, loaded or tapped. */
@Composable
internal fun RouteEditor(
    route: Route,
    tunnels: List<Tunnel>,
    onSave: (Route) -> Unit,
    onDelete: () -> Unit,
    onClose: () -> Unit,
) {
    val context = LocalContext.current
    val resources = LocalResources.current
    var name by remember { mutableStateOf(route.name) }
    var text by remember { mutableStateOf(route.networks.replace(",", "\n")) }
    var target by remember { mutableStateOf(route.target) }
    var problem by remember { mutableStateOf<String?>(null) }
    val parsed = remember(text) { Mobile.parseDestinations(text) }

    fun append(networks: String) {
        text = (text.trimEnd() + "\n" + networks).trim()
        problem = null
    }

    val filePicker = rememberLauncherForActivityResult(OpenDocument()) { uri ->
        if (uri != null) {
            val list = context.readText(uri, MAX_LIST_SIZE)
            if (list != null) append(list) else problem = resources.getString(R.string.list_unreadable)
        }
    }

    Dialog(
        onDismissRequest = onClose,
        properties = DialogProperties(
            dismissOnClickOutside = false,
            usePlatformDefaultWidth = false,
            decorFitsSystemWindows = false,
        ),
    ) {
        Surface(Modifier.fillMaxSize()) {
            Column(
                Modifier.safeDrawingPadding().verticalScroll(rememberScrollState()).padding(24.dp),
                verticalArrangement = Arrangement.spacedBy(16.dp),
            ) {
                Text(
                    stringResource(if (route.id == 0L) R.string.new_route else R.string.edit_route),
                    style = MaterialTheme.typography.headlineMedium,
                )
                OutlinedTextField(
                    value = text,
                    onValueChange = {
                        text = it
                        problem = null
                    },
                    modifier = Modifier.fillMaxWidth(),
                    label = { Text(stringResource(R.string.route_networks)) },
                    placeholder = { Text(stringResource(R.string.route_networks_example)) },
                    isError = parsed.badCount > 0,
                    supportingText = {
                        Text(
                            when {
                                parsed.badCount > 0 -> parsed.firstBad
                                parsed.count == 0L -> stringResource(R.string.route_networks_hint)
                                else -> pluralStringResource(R.plurals.networks, parsed.count.toInt(), parsed.count.toInt())
                            },
                        )
                    },
                    maxLines = 8,
                    keyboardOptions = KeyboardOptions(autoCorrectEnabled = false, keyboardType = KeyboardType.Ascii),
                )
                if (parsed.count == 1L && parsed.badCount == 0L) {
                    if (parsed.domains == 0L) Sizes(parsed.list) { text = it } else Parents(parsed.list) { text = it }
                }
                if (parsed.domains > 0) {
                    Text(stringResource(R.string.route_domain_hint), style = MaterialTheme.typography.bodySmall)
                }
                if (parsed.count > parsed.domains) Text(stringResource(R.string.route_address_hint), style = MaterialTheme.typography.bodySmall)

                Text(stringResource(R.string.route_presets), style = MaterialTheme.typography.titleMedium)
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Preset(stringResource(R.string.preset_private)) { append(PRIVATE_NETWORKS) }
                    Preset(stringResource(R.string.preset_wifi)) {
                        val networks = context.wifiNetworks()
                        if (networks.isEmpty()) problem = resources.getString(R.string.preset_no_wifi)
                        else append(networks.joinToString("\n"))
                    }
                    for (tunnel in tunnels) {
                        // Whole-internet tunnels have nothing useful to offer here.
                        val networks = tunnel.info?.routes?.let { Mobile.parseDestinations(it).list }.orEmpty()
                        if (networks.isNotEmpty() && tunnel.info?.full == false) {
                            Preset(stringResource(R.string.preset_tunnel, tunnel.name)) { append(networks.replace(",", "\n")) }
                        }
                    }
                    Preset(stringResource(R.string.preset_file)) { filePicker.launch(arrayOf("*/*")) }
                }
                problem?.let { Text(it, color = MaterialTheme.colorScheme.error) }

                Text(stringResource(R.string.route_target), style = MaterialTheme.typography.titleMedium)
                Column(Modifier.selectableGroup()) {
                    for (tunnel in tunnels) {
                        val value = tunnelTarget(tunnel.name)
                        Choice(tunnel.name, tunnel.info?.endpoint.orEmpty(), target == value, { target = value })
                    }
                    Choice(
                        stringResource(R.string.action_direct), stringResource(R.string.action_direct_detail),
                        target == Mobile.ActionDirect, { target = Mobile.ActionDirect },
                    )
                    Choice(
                        stringResource(R.string.action_block), stringResource(R.string.action_block_detail),
                        target == Mobile.ActionBlock, { target = Mobile.ActionBlock },
                    )
                }
                OutlinedTextField(
                    value = name,
                    onValueChange = { name = it.take(40) },
                    modifier = Modifier.fillMaxWidth(),
                    label = { Text(stringResource(R.string.route_name)) },
                    singleLine = true,
                )
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button(
                        enabled = parsed.count > 0 && parsed.badCount == 0L,
                        onClick = { onSave(route.copy(name = name.trim(), networks = parsed.list, target = target)) },
                    ) { Text(stringResource(R.string.save)) }
                    TextButton(onClick = onClose) { Text(stringResource(R.string.cancel)) }
                    if (route.id != 0L) {
                        TextButton(onClick = onDelete) {
                            Text(stringResource(R.string.delete), color = MaterialTheme.colorScheme.error)
                        }
                    }
                }
            }
        }
    }
}

/** Turns an address into the network around it, so nobody has to know the notation. */
@Composable
private fun Sizes(network: String, onResize: (String) -> Unit) {
    val ipv6 = ':' in network
    val sizes = if (ipv6) listOf(128L, 64L, 48L) else listOf(32L, 24L, 16L)
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        for (bits in sizes) {
            Preset(
                if (bits == sizes[0]) stringResource(R.string.size_device) else stringResource(R.string.size_network, bits),
            ) { runCatching { Mobile.resizeNetwork(network, bits) }.onSuccess(onResize) }
        }
    }
}

/** Offers the domains above, because "cdn.www.example.com" rarely is all that is meant. */
@Composable
private fun Parents(domain: String, onSelect: (String) -> Unit) {
    val parents = parentDomains(domain)
    if (parents.isEmpty()) return
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        for (parent in parents) Preset(parent) { onSelect(parent) }
    }
}

/** All domains above [domain], except the top level. */
internal fun parentDomains(domain: String): List<String> =
    generateSequence(domain) { it.substringAfter('.', "") }.drop(1).takeWhile { '.' in it }.toList()

@Composable
private fun Preset(text: String, onClick: () -> Unit) = AssistChip(onClick = onClick, label = { Text(text) })

/** The networks of the Wi-Fi the phone is connected to. */
private fun Context.wifiNetworks(): List<String> {
    val manager = getSystemService(ConnectivityManager::class.java)
    @Suppress("DEPRECATION") // The replacement only reports networks later, not right now.
    return manager.allNetworks
        .filter {
            val capabilities = manager.getNetworkCapabilities(it)
            capabilities?.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) == true &&
                capabilities.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
        }
        .flatMap { manager.getLinkProperties(it)?.linkAddresses.orEmpty() }
        .filterNot { it.address.isLinkLocalAddress }
        .mapNotNull { address ->
            runCatching { Mobile.resizeNetwork(address.address.hostAddress, address.prefixLength.toLong()) }.getOrNull()
        }
        .distinct()
}
