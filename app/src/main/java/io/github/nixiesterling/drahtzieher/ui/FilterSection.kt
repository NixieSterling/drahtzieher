package io.github.nixiesterling.drahtzieher.ui

import android.content.Intent
import android.net.Uri
import android.text.format.DateUtils
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import io.github.nixiesterling.drahtzieher.R
import io.github.nixiesterling.drahtzieher.core.mobile.Mobile
import io.github.nixiesterling.drahtzieher.data.BlocklistSource
import io.github.nixiesterling.drahtzieher.data.BlocklistSource.Kind
import io.github.nixiesterling.drahtzieher.data.BlocklistStore
import io.github.nixiesterling.drahtzieher.data.FilterSettings
import io.github.nixiesterling.drahtzieher.data.UpdateMode
import io.github.nixiesterling.drahtzieher.data.normalizeDomain
import io.github.nixiesterling.drahtzieher.vpn.DnsFilter
import io.github.nixiesterling.drahtzieher.vpn.VpnState

private const val PROJECT = "https://github.com/hagezi/dns-blocklists"

/** Switches the filter for names and shows the state of its lists. */
@Composable
fun FilterSection() {
    val context = LocalContext.current
    val settings = remember { FilterSettings(context) }
    val store = remember { BlocklistStore(context) }
    val state by DnsFilter.state.collectAsState()
    var enabled by remember { mutableStateOf(settings.enabled) }
    var selected by remember { mutableStateOf(settings.lists) }
    var managing by remember { mutableStateOf(false) }

    LabeledSwitch(stringResource(R.string.filter_title), stringResource(R.string.filter_hint), enabled) {
        settings.enabled = it
        enabled = it
        DnsFilter.changed(context)
    }
    if (enabled) {
        val lists = remember(state, selected) { store.sources.filter { it.id in selected }.map { it to store.status(it) } }
        if (lists.isEmpty()) Text(stringResource(R.string.filter_no_lists), style = MaterialTheme.typography.bodySmall)
        for ((source, status) in lists) {
            Counter(
                source.name,
                if (status.checked == 0L) stringResource(R.string.filter_not_downloaded)
                else stringResource(R.string.filter_entries, status.entries, ago(status.checked)),
            )
            status.error?.let { Problem(stringResource(R.string.filter_error, source.name, it)) }
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedButton(onClick = { managing = true }) { Text(stringResource(R.string.filter_manage)) }
            if (lists.isNotEmpty()) UpdateButton(state.downloading)
        }
    }
    if (managing) {
        FilterManager(settings, store, selected, { selected = it }) { managing = false }
    }
}

@Composable
private fun ago(time: Long) =
    DateUtils.getRelativeTimeSpanString(time, System.currentTimeMillis(), DateUtils.MINUTE_IN_MILLIS).toString()

@Composable
private fun Problem(text: String) =
    Text(text, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)

/** Downloads the lists now. Without the VPN, that happens outside of any tunnel, so it asks first. */
@Composable
private fun UpdateButton(downloading: Boolean) {
    val context = LocalContext.current
    val vpn by VpnState.current.collectAsState()
    var asking by remember { mutableStateOf(false) }
    Button(enabled = !downloading, onClick = {
        if (vpn is VpnState.On) DnsFilter.updateNow(context) else asking = true
    }) { Text(stringResource(if (downloading) R.string.filter_downloading else R.string.filter_update_now)) }
    if (asking) {
        AlertDialog(
            onDismissRequest = { asking = false },
            title = { Text(stringResource(R.string.filter_direct_title)) },
            text = { Text(stringResource(R.string.filter_direct_detail)) },
            confirmButton = {
                TextButton(onClick = {
                    asking = false
                    DnsFilter.updateNow(context)
                }) { Text(stringResource(R.string.filter_direct_confirm)) }
            },
            dismissButton = { TextButton(onClick = { asking = false }) { Text(stringResource(R.string.cancel)) } },
        )
    }
}

/** Chooses lists, own domains and when to update. */
@Composable
private fun FilterManager(
    settings: FilterSettings,
    store: BlocklistStore,
    selected: Set<String>,
    onSelected: (Set<String>) -> Unit,
    onClose: () -> Unit,
) {
    val context = LocalContext.current
    var sources by remember { mutableStateOf(store.sources) }
    var adding by remember { mutableStateOf(false) }

    fun choose(lists: Set<String>) {
        settings.lists = lists
        onSelected(lists)
        DnsFilter.changed(context)
    }

    /** Lists of the same kind contain each other, so one replaces the other. */
    @Composable
    fun OneOf(kind: Kind, none: String) {
        val all = sources.filter { it.kind == kind }
        val others = selected - all.map { it.id }.toSet()
        Column(Modifier.selectableGroup()) {
            Choice(none, "", all.none { it.id in selected }, { choose(others) })
            for (source in all) {
                Choice(source.name, detail(source), source.id in selected, { choose(others + source.id) })
            }
        }
    }

    Dialog(onClose, DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        Surface(Modifier.fillMaxSize()) {
            Column(
                Modifier.safeDrawingPadding().verticalScroll(rememberScrollState()).padding(24.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Text(stringResource(R.string.filter_lists), style = MaterialTheme.typography.headlineMedium)
                Text(stringResource(R.string.filter_lists_hint), style = MaterialTheme.typography.bodySmall)
                TextButton(onClick = {
                    // There may be no browser.
                    runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(PROJECT))) }
                }) { Text(stringResource(R.string.filter_project)) }

                Text(stringResource(R.string.filter_level), style = MaterialTheme.typography.titleLarge)
                OneOf(Kind.LEVEL, stringResource(R.string.filter_none))
                Text(stringResource(R.string.filter_threats), style = MaterialTheme.typography.titleLarge)
                Text(stringResource(R.string.filter_threats_hint), style = MaterialTheme.typography.bodySmall)
                OneOf(Kind.THREATS, stringResource(R.string.filter_none))
                for (source in sources.filter { it.kind == Kind.BYPASS }) {
                    LabeledSwitch(source.name, stringResource(R.string.filter_bypass_hint), source.id in selected) {
                        choose(if (it) selected + source.id else selected - source.id)
                    }
                }

                Text(stringResource(R.string.filter_custom), style = MaterialTheme.typography.titleLarge)
                for (source in sources.filter { it.kind == Kind.CUSTOM }) {
                    LabeledSwitch(source.name, "", source.id in selected) {
                        choose(if (it) selected + source.id else selected - source.id)
                    }
                    TextButton(onClick = {
                        store.removeCustom(source)
                        sources = store.sources
                        choose(selected - source.id)
                    }) { Text(stringResource(R.string.delete)) }
                }
                OutlinedButton(onClick = { adding = true }) { Text(stringResource(R.string.filter_add_list)) }

                Text(stringResource(R.string.filter_own), style = MaterialTheme.typography.titleLarge)
                OwnDomains(settings)

                Text(stringResource(R.string.filter_updates), style = MaterialTheme.typography.titleLarge)
                Updates(store)
                TextButton(onClick = onClose) { Text(stringResource(R.string.close)) }
            }
        }
    }
    if (adding) {
        InputDialog(
            title = stringResource(R.string.filter_add_list),
            hint = stringResource(R.string.filter_add_list_hint),
            check = { it.trim().also(Mobile::checkListAddress) },
            onClose = { adding = false },
        ) {
            val id = store.addCustom(it)
            sources = store.sources
            choose(selected + id)
        }
    }
}

@Composable
private fun detail(source: BlocklistSource) = when (source.id) {
    "light" -> stringResource(R.string.filter_light)
    BlocklistStore.RECOMMENDED -> stringResource(R.string.filter_recommended)
    "ultimate" -> stringResource(R.string.filter_ultimate)
    "tif" -> stringResource(R.string.filter_tif)
    else -> ""
}

@Composable
private fun OwnDomains(settings: FilterSettings) {
    val context = LocalContext.current
    var allowed by remember { mutableStateOf(settings.allowed) }
    var blocked by remember { mutableStateOf(settings.blocked) }
    var adding by remember { mutableStateOf<Boolean?>(null) }

    fun changed() {
        allowed = settings.allowed
        blocked = settings.blocked
        DnsFilter.changed(context)
    }

    Text(stringResource(R.string.filter_own_hint), style = MaterialTheme.typography.bodySmall)
    for ((domains, label) in listOf(allowed to R.string.filter_allowed, blocked to R.string.filter_blocked)) {
        for (domain in domains) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text(domain)
                    Text(stringResource(label), style = MaterialTheme.typography.bodySmall)
                }
                TextButton(onClick = {
                    settings.forget(domain)
                    changed()
                }) { Text(stringResource(R.string.delete)) }
            }
        }
    }
    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        OutlinedButton(onClick = { adding = true }) { Text(stringResource(R.string.live_allow_domain)) }
        OutlinedButton(onClick = { adding = false }) { Text(stringResource(R.string.live_block_domain)) }
    }
    adding?.let { allow ->
        InputDialog(
            title = stringResource(if (allow) R.string.live_allow_domain else R.string.live_block_domain),
            hint = stringResource(R.string.filter_domain_hint),
            check = ::normalizeDomain,
            onClose = { adding = null },
        ) {
            if (allow) settings.allow(it) else settings.block(it)
            changed()
        }
    }
}

@Composable
private fun Updates(store: BlocklistStore) {
    val context = LocalContext.current
    var mode by remember { mutableStateOf(store.updates) }
    Text(stringResource(R.string.filter_updates_hint), style = MaterialTheme.typography.bodySmall)
    Column(Modifier.selectableGroup()) {
        for ((choice, title) in listOf(
            UpdateMode.UNMETERED to R.string.filter_updates_unmetered,
            UpdateMode.ALWAYS to R.string.filter_updates_always,
            UpdateMode.NEVER to R.string.filter_updates_never,
        )) {
            Choice(stringResource(title), "", mode == choice, {
                store.updates = choice
                mode = choice
                DnsFilter.changed(context)
            })
        }
    }
}

/** Asks for a text. [check] returns it in its final form or throws an exception with the reason. */
@Composable
private fun InputDialog(title: String, hint: String, check: (String) -> String, onClose: () -> Unit, onSave: (String) -> Unit) {
    var input by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    AlertDialog(
        onDismissRequest = onClose,
        title = { Text(title) },
        text = {
            OutlinedTextField(
                value = input,
                onValueChange = {
                    input = it
                    error = null
                },
                modifier = Modifier.fillMaxWidth(),
                supportingText = { Text(error ?: hint) },
                isError = error != null,
                singleLine = true,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
            )
        },
        confirmButton = {
            TextButton(enabled = input.isNotBlank(), onClick = {
                runCatching { check(input) }
                    .onSuccess {
                        onClose()
                        onSave(it)
                    }
                    .onFailure { error = it.message }
            }) { Text(stringResource(R.string.save)) }
        },
        dismissButton = { TextButton(onClick = onClose) { Text(stringResource(R.string.cancel)) } },
    )
}
