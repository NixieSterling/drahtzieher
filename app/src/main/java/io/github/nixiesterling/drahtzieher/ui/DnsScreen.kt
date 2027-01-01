package io.github.nixiesterling.drahtzieher.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import io.github.nixiesterling.drahtzieher.R
import io.github.nixiesterling.drahtzieher.core.mobile.DNSStatus
import io.github.nixiesterling.drahtzieher.core.mobile.Mobile
import io.github.nixiesterling.drahtzieher.data.DnsSettings
import io.github.nixiesterling.drahtzieher.vpn.VpnState
import kotlinx.coroutines.delay

private class Provider(val name: String, val servers: String)

private val providers = listOf(
    Provider("Quad9", "9.9.9.9,149.112.112.112"),
    Provider("Cloudflare", "1.1.1.1,1.0.0.1"),
)

/** Lets the user choose DNS servers and shows whether they answer. */
@Composable
fun DnsScreen(modifier: Modifier = Modifier) {
    val context = LocalContext.current
    val focus = LocalFocusManager.current
    val settings = remember { DnsSettings(context) }
    val vpn by VpnState.current.collectAsState()
    var servers by remember { mutableStateOf(settings.servers) }
    val isPreset = servers.isEmpty() || providers.any { it.servers == servers }
    var custom by rememberSaveable { mutableStateOf(!isPreset) }
    var input by rememberSaveable { mutableStateOf(if (isPreset) "" else servers) }
    var error by remember { mutableStateOf<String?>(null) }

    // Takes effect immediately, the VPN does not have to restart.
    fun use(choice: String) {
        settings.servers = choice
        servers = choice
        (vpn as? VpnState.On)?.engine?.setCustomDNS(choice)
    }

    Column(
        modifier = modifier.imePadding().verticalScroll(rememberScrollState()).padding(24.dp),
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        Text(stringResource(R.string.dns_title), style = MaterialTheme.typography.headlineMedium)
        Text(stringResource(R.string.dns_hint), style = MaterialTheme.typography.bodySmall)
        Column(Modifier.selectableGroup()) {
            Choice(
                title = stringResource(R.string.dns_automatic),
                detail = stringResource(R.string.dns_automatic_detail),
                selected = !custom && servers.isEmpty(),
                onSelect = {
                    custom = false
                    use("")
                },
            )
            for (provider in providers) {
                Choice(
                    title = provider.name,
                    detail = provider.servers.replace(",", ", "),
                    selected = !custom && servers == provider.servers,
                    onSelect = {
                        custom = false
                        use(provider.servers)
                    },
                )
            }
            Choice(
                title = stringResource(R.string.dns_custom),
                detail = stringResource(R.string.dns_custom_detail),
                selected = custom,
                onSelect = { custom = true },
            )
        }
        if (custom) {
            OutlinedTextField(
                value = input,
                onValueChange = {
                    input = it
                    error = null
                },
                modifier = Modifier.fillMaxWidth(),
                label = { Text(stringResource(R.string.dns_addresses)) },
                isError = error != null,
                supportingText = error?.let { { Text(it) } },
                singleLine = true,
            )
            Button(
                enabled = input.isNotBlank(),
                onClick = {
                    runCatching { Mobile.normalizeDNS(input) }
                        .onSuccess {
                            input = it
                            use(it)
                            focus.clearFocus()
                        }
                        .onFailure { error = it.message }
                },
            ) { Text(stringResource(R.string.dns_apply)) }
        }
        Text(stringResource(R.string.dns_unencrypted), style = MaterialTheme.typography.bodySmall)

        HorizontalDivider()
        FilterSection()

        HorizontalDivider()
        Text(stringResource(R.string.dns_status), style = MaterialTheme.typography.titleMedium)
        when (val state = vpn) {
            is VpnState.On -> Status(state)
            else -> Text(stringResource(R.string.dns_status_off), style = MaterialTheme.typography.bodySmall)
        }
    }
}

@Composable
private fun Status(state: VpnState.On) {
    val status: DNSStatus by key(state) {
        produceState(state.engine.dnsStatus()) {
            while (true) {
                delay(1000)
                value = state.engine.dnsStatus()
            }
        }
    }
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Counter(
            stringResource(R.string.dns_in_use),
            status.servers.replace(",", "\n").ifEmpty { stringResource(R.string.dns_none) },
        )
        for (zone in status.zones.lines().map { it.split('\t') }) {
            if (zone.size == 3) {
                Counter(zone[0], stringResource(R.string.dns_zone, zone[1].replace(",", "\n"), zone[2]))
            }
        }
        Counter(stringResource(R.string.dns_answered), "%,d".format(status.answered))
        Counter(stringResource(R.string.dns_blocked), "%,d".format(status.blocked))
        Counter(stringResource(R.string.dns_failed), "%,d".format(status.failed))
        if (status.lastError.isNotEmpty()) {
            Text(
                stringResource(R.string.dns_last_error, status.lastError),
                style = MaterialTheme.typography.bodySmall,
            )
        }
    }
}
