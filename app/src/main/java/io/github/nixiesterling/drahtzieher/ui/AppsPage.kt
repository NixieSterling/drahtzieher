package io.github.nixiesterling.drahtzieher.ui

import androidx.compose.foundation.Image
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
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
import io.github.nixiesterling.drahtzieher.data.InstalledApp
import io.github.nixiesterling.drahtzieher.data.RuleStore
import io.github.nixiesterling.drahtzieher.data.TunnelStore
import io.github.nixiesterling.drahtzieher.data.tunnelTarget
import io.github.nixiesterling.drahtzieher.vpn.VpnState
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** Lets the user choose a way for each app: through the tunnel, direct or blocked. */
@Composable
internal fun AppsPage() {
    val context = LocalContext.current
    val store = remember { RuleStore(context) }
    val directory = remember { AppDirectory(context) }
    val apps by produceState<List<InstalledApp>?>(null) {
        value = withContext(Dispatchers.Default) { directory.installed() }
    }
    var rules by remember { mutableStateOf(store.apps()) }
    var others by remember { mutableStateOf(store.others) }
    var search by rememberSaveable { mutableStateOf("") }
    var rulesOnly by rememberSaveable { mutableStateOf(false) }
    var showSystem by rememberSaveable { mutableStateOf(false) }
    var choosing by remember { mutableStateOf<InstalledApp?>(null) }
    var choosingOthers by remember { mutableStateOf(false) }

    val shown = apps.orEmpty().filter {
        val hasRule = it.uid in rules
        it.matches(search) && (hasRule || !rulesOnly) && (hasRule || showSystem || !it.system || search.isNotBlank())
    }

    LazyColumn(Modifier.imePadding()) {
        item {
            Column(
                Modifier.padding(start = 24.dp, end = 24.dp, top = 16.dp, bottom = 8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(stringResource(R.string.apps_hint), style = MaterialTheme.typography.bodySmall)
                OutlinedTextField(
                    value = search,
                    onValueChange = { search = it },
                    modifier = Modifier.fillMaxWidth(),
                    label = { Text(stringResource(R.string.apps_search)) },
                    singleLine = true,
                )
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    FilterChip(
                        selected = rulesOnly,
                        onClick = { rulesOnly = !rulesOnly },
                        label = { Text(stringResource(R.string.apps_rules_only)) },
                    )
                    FilterChip(
                        selected = showSystem,
                        onClick = { showSystem = !showSystem },
                        label = { Text(stringResource(R.string.apps_show_system)) },
                    )
                }
            }
            AppRow(stringResource(R.string.apps_others), null, others, null, directory) { choosingOthers = true }
            HorizontalDivider()
        }
        if (apps == null) item { Text(stringResource(R.string.apps_loading), Modifier.padding(24.dp)) }
        items(shown, key = { it.uid }) { app ->
            AppRow(app.name, app.packages.first(), rules[app.uid] ?: Mobile.ActionDefault, app, directory) { choosing = app }
            HorizontalDivider()
        }
    }

    choosing?.let { app ->
        AppRuleDialog(app.uid, app.name, app.packages) {
            choosing = null
            rules = store.apps()
        }
    }
    if (choosingOthers) {
        ActionDialog(
            title = stringResource(R.string.apps_others),
            actions = listOf(Mobile.ActionDefault, Mobile.ActionDirect, Mobile.ActionBlock),
            selected = others,
            defaultDetail = stringResource(R.string.action_others_default_detail),
            onSelect = {
                store.others = it
                others = it
                VpnState.applyRules(context)
            },
            onClose = { choosingOthers = false },
        )
    }
}

/** Lets the user choose the rule for one app, which can consist of several [packages]. */
@Composable
internal fun AppRuleDialog(uid: Int, name: String, packages: List<String>, onClose: () -> Unit) {
    val context = LocalContext.current
    val store = remember { RuleStore(context) }
    val tunnels = remember { TunnelStore(context).names() }
    ActionDialog(
        title = name,
        actions = listOf(Mobile.ActionDefault, Mobile.ActionTunnel) + tunnels.map(::tunnelTarget) +
            listOf(Mobile.ActionDirect, Mobile.ActionBlock),
        selected = remember { store.apps()[uid] ?: Mobile.ActionDefault },
        defaultDetail = stringResource(R.string.action_default_detail),
        onSelect = {
            store.setApp(packages, it)
            VpnState.applyRules(context)
        },
        onClose = onClose,
    )
}

@Composable
private fun AppRow(
    name: String,
    detail: String?,
    action: String,
    app: InstalledApp?,
    directory: AppDirectory,
    onClick: () -> Unit,
) {
    // Loading all icons at once would take seconds, so each row gets its own.
    val icon by produceState(app?.let { directory.cached(it.uid) }, app?.uid) {
        if (app != null) value = withContext(Dispatchers.Default) { directory.find(app.uid) }
    }
    Row(
        Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 24.dp, vertical = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(16.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(32.dp)) {
            icon?.icon?.let {
                Image(remember(it) { it.asImageBitmap() }, contentDescription = null, Modifier.size(32.dp))
            }
        }
        Column(Modifier.weight(1f)) {
            Text(name, maxLines = 1, overflow = TextOverflow.Ellipsis)
            if (detail != null) {
                Text(
                    detail,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    style = MaterialTheme.typography.bodySmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
        Text(
            targetName(action),
            color = when (action) {
                Mobile.ActionBlock -> MaterialTheme.colorScheme.error
                Mobile.ActionDefault -> MaterialTheme.colorScheme.onSurfaceVariant
                else -> MaterialTheme.colorScheme.primary
            },
        )
    }
}

@Composable
private fun ActionDialog(
    title: String,
    actions: List<String>,
    selected: String,
    defaultDetail: String,
    onSelect: (String) -> Unit,
    onClose: () -> Unit,
) {
    AlertDialog(
        onDismissRequest = onClose,
        title = { Text(title) },
        text = {
            Column(Modifier.selectableGroup().verticalScroll(rememberScrollState())) {
                for (action in actions) {
                    Choice(
                        title = targetName(action),
                        detail = when (action) {
                            Mobile.ActionTunnel -> stringResource(R.string.action_tunnel_detail)
                            Mobile.ActionDirect -> stringResource(R.string.action_direct_detail)
                            Mobile.ActionBlock -> stringResource(R.string.action_block_detail)
                            Mobile.ActionDefault -> defaultDetail
                            else -> stringResource(R.string.action_named_tunnel_detail)
                        },
                        selected = action == selected,
                        onSelect = {
                            onSelect(action)
                            onClose()
                        },
                    )
                }
            }
        },
        confirmButton = { TextButton(onClick = onClose) { Text(stringResource(R.string.cancel)) } },
    )
}
