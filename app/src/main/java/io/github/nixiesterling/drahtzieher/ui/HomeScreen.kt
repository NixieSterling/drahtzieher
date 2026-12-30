package io.github.nixiesterling.drahtzieher.ui

import android.Manifest
import android.app.Activity
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.net.VpnService
import android.os.Build
import android.provider.Settings
import android.text.format.DateUtils
import android.text.format.Formatter
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts.RequestPermission
import androidx.activity.result.contract.ActivityResultContracts.StartActivityForResult
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import io.github.nixiesterling.drahtzieher.R
import io.github.nixiesterling.drahtzieher.core.mobile.DNSStatus
import io.github.nixiesterling.drahtzieher.core.mobile.Mobile
import io.github.nixiesterling.drahtzieher.core.mobile.Stats
import io.github.nixiesterling.drahtzieher.core.mobile.TunnelStatus
import io.github.nixiesterling.drahtzieher.data.RuleStore
import io.github.nixiesterling.drahtzieher.data.TunnelStore
import io.github.nixiesterling.drahtzieher.vpn.TrafficService
import io.github.nixiesterling.drahtzieher.vpn.VpnState
import kotlinx.coroutines.delay

@Composable
fun HomeScreen(modifier: Modifier = Modifier) {
    val context = LocalContext.current
    val state by VpnState.current.collectAsState()
    var denied by remember { mutableStateOf(false) }

    val vpnPermission = rememberLauncherForActivityResult(StartActivityForResult()) { result ->
        denied = result.resultCode != Activity.RESULT_OK
        if (!denied) context.startForegroundService(TrafficService.startIntent(context))
    }
    fun start() {
        denied = false
        // Returns null if the user has already agreed.
        val request = VpnService.prepare(context)
        if (request != null) vpnPermission.launch(request)
        else context.startForegroundService(TrafficService.startIntent(context))
    }
    // The VPN also works without notifications, so the answer does not matter.
    val notificationPermission = rememberLauncherForActivityResult(RequestPermission()) { start() }

    val on = state as? VpnState.On
    val readings = on?.let { readings(it) }

    Column(
        modifier = modifier.verticalScroll(rememberScrollState()).padding(24.dp),
        verticalArrangement = Arrangement.spacedBy(24.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Text(stringResource(R.string.app_name), style = MaterialTheme.typography.headlineLarge)
        Text(statusText(state, readings, denied), textAlign = TextAlign.Center)

        if (readings != null) Problem(readings.dns)
        if (readings != null) {
            Counters(readings)
            Button(onClick = { context.startService(TrafficService.stopIntent(context)) }) {
                Text(stringResource(R.string.stop))
            }
        } else {
            Button(onClick = {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                    notificationPermission.launch(Manifest.permission.POST_NOTIFICATIONS)
                } else {
                    start()
                }
            }) {
                Text(stringResource(R.string.start))
            }
        }
        val profiles = rememberProfiles()
        ProfileSection(profiles)
        TunnelList(remember(profiles.active.id) { TunnelStore(context) }, onSelectionChanged = {
            VpnState.restart(context)
        })
        key(profiles.active.id) { ProtocolSwitches() }
        Text(
            stringResource(R.string.core_version, Mobile.version()),
            style = MaterialTheme.typography.bodySmall,
        )
        Licenses()
    }
}

/** Blocks IPv4 or IPv6 for all apps. */
@Composable
private fun ProtocolSwitches() {
    val context = LocalContext.current
    val store = remember { RuleStore(context) }
    var blockIPv4 by remember { mutableStateOf(store.blockIPv4) }
    var blockIPv6 by remember { mutableStateOf(store.blockIPv6) }
    Column {
        ProtocolSwitch(stringResource(R.string.block_ipv4), stringResource(R.string.block_ipv4_detail), blockIPv4) {
            store.blockIPv4 = it
            blockIPv4 = it
            VpnState.applyRules(context)
        }
        ProtocolSwitch(stringResource(R.string.block_ipv6), stringResource(R.string.block_ipv6_detail), blockIPv6) {
            store.blockIPv6 = it
            blockIPv6 = it
            VpnState.applyRules(context)
        }
    }
}

@Composable
private fun ProtocolSwitch(title: String, detail: String, checked: Boolean, onChange: (Boolean) -> Unit) {
    Row(
        Modifier.fillMaxWidth().toggleable(checked, role = Role.Switch, onValueChange = onChange).padding(vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            Text(title, style = MaterialTheme.typography.titleMedium)
            Text(detail, style = MaterialTheme.typography.bodySmall)
        }
        Switch(checked = checked, onCheckedChange = null)
    }
}

/** Points out why nothing works, if DNS shows it. */
@Composable
private fun Problem(dns: DNSStatus) {
    val context = LocalContext.current
    // Some Android versions, such as GrapheneOS, let users deny network access.
    val forbidden = dns.forbidden ||
        context.checkSelfPermission(Manifest.permission.INTERNET) != PackageManager.PERMISSION_GRANTED
    if (!forbidden && (dns.failed == 0L || dns.answered > 0)) return
    Text(
        stringResource(if (forbidden) R.string.network_forbidden else R.string.dns_not_working),
        color = MaterialTheme.colorScheme.error,
        textAlign = TextAlign.Center,
    )
    if (forbidden) {
        OutlinedButton(onClick = {
            val settings = Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS)
            context.startActivity(settings.setData(Uri.fromParts("package", context.packageName, null)))
        }) {
            Text(stringResource(R.string.open_settings))
        }
    }
}

/** What the core reports once per second. */
private class Readings(
    val stats: Stats,
    val tunnel: TunnelStatus?,
    val others: Map<String, TunnelStatus>,
    val dns: DNSStatus,
)

@Composable
private fun readings(state: VpnState.On): Readings {
    fun read() = Readings(
        stats = state.engine.stats(),
        tunnel = state.tunnel?.let(state.engine::tunnelStatus),
        others = state.others.mapNotNull { name -> state.engine.tunnelStatus(name)?.let { name to it } }.toMap(),
        dns = state.engine.dnsStatus(),
    )
    val readings by key(state) {
        produceState(read()) {
            while (true) {
                delay(1000)
                value = read()
            }
        }
    }
    return readings
}

@Composable
private fun statusText(state: VpnState, readings: Readings?, denied: Boolean): String = when (state) {
    is VpnState.On -> when {
        state.tunnel == null -> stringResource(R.string.status_direct)
        readings != null && readings.tunnel == null && !TunnelStore(LocalContext.current).exists(state.tunnel) ->
            stringResource(R.string.status_missing, state.tunnel)
        // Without a status it did not start, because the tunnel that carries it is missing.
        readings != null && readings.tunnel == null -> stringResource(R.string.status_outer_missing, state.tunnel)
        readings?.tunnel?.outerWaiting == true -> stringResource(R.string.status_outer_waiting, state.tunnel, readings.tunnel.outer)
        readings?.tunnel?.refused == true -> stringResource(R.string.status_refused, readings.tunnel.outer, state.tunnel)
        readings?.tunnel?.notFound == true -> stringResource(R.string.status_not_found, state.tunnel)
        readings?.tunnel?.waiting == true -> stringResource(R.string.status_waiting, state.tunnel)
        readings?.tunnel?.noData == true -> stringResource(R.string.status_no_data, state.tunnel)
        else -> stringResource(R.string.status_tunnel, state.tunnel)
    }
    is VpnState.Failed -> stringResource(R.string.status_failed, state.reason)
    VpnState.Off -> stringResource(if (denied) R.string.permission_denied else R.string.status_off)
}

@Composable
private fun Counters(readings: Readings) {
    val context = LocalContext.current
    val stats = readings.stats
    Column(modifier = Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        val lastHandshake = readings.tunnel?.lastHandshake ?: 0
        if (lastHandshake > 0) {
            Counter(
                stringResource(R.string.last_handshake),
                DateUtils.getRelativeTimeSpanString(
                    lastHandshake * 1000, System.currentTimeMillis(), DateUtils.SECOND_IN_MILLIS,
                ).toString(),
            )
        }
        for ((name, status) in readings.others) {
            Counter(
                stringResource(R.string.other_tunnel, name),
                stringResource(
                    when {
                        status.outerWaiting -> R.string.tunnel_outer_waiting
                        status.refused -> R.string.tunnel_refused
                        status.notFound -> R.string.tunnel_not_found
                        status.waiting -> R.string.tunnel_waiting
                        else -> R.string.tunnel_connected
                    },
                    status.outer,
                ),
            )
        }
        Counter(
            stringResource(R.string.connections),
            stringResource(R.string.connections_value, stats.active, stats.total),
        )
        Counter(stringResource(R.string.sent), Formatter.formatShortFileSize(context, stats.sent))
        Counter(stringResource(R.string.received), Formatter.formatShortFileSize(context, stats.received))
    }
}

@Composable
internal fun Counter(label: String, value: String) {
    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
        Text(label)
        Text(value)
    }
}
