package io.github.nixiesterling.drahtzieher.ui

import android.Manifest
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts.RequestMultiplePermissions
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectableGroup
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
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import io.github.nixiesterling.drahtzieher.R
import io.github.nixiesterling.drahtzieher.data.Place
import io.github.nixiesterling.drahtzieher.data.Profile
import io.github.nixiesterling.drahtzieher.data.ProfileStore
import io.github.nixiesterling.drahtzieher.vpn.PlaceWatcher
import io.github.nixiesterling.drahtzieher.vpn.VpnState
import io.github.nixiesterling.drahtzieher.vpn.WifiNameProblem
import io.github.nixiesterling.drahtzieher.vpn.wifiNameProblem
import kotlinx.coroutines.delay

private const val MAX_NAME = 30

/** What the user is choosing a profile for. */
private class Assigning(val title: String, val current: Long?, val wifi: String? = null, val assign: (Long) -> Unit)

/** Adds, renames and deletes profiles, and connects them with networks. */
@Composable
fun ProfileManager(profiles: Profiles, onClose: () -> Unit) {
    val context = LocalContext.current
    val store = remember { ProfileStore(context) }
    var assigning by remember { mutableStateOf<Assigning?>(null) }
    var naming by remember { mutableStateOf<Naming?>(null) }
    var deleting by remember { mutableStateOf<Profile?>(null) }

    /** The network may now belong to another profile. */
    fun assignmentsChanged() {
        if (store.automatic) VpnState.restart(context)
    }

    @Composable
    fun nameOf(id: Long) = profileName(profiles.all.find { it.id == id } ?: profiles.all.first())

    Dialog(onClose, DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        Surface(Modifier.fillMaxSize()) {
            Column(
                Modifier.safeDrawingPadding().verticalScroll(rememberScrollState()).padding(24.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Text(stringResource(R.string.profiles), style = MaterialTheme.typography.headlineMedium)
                Text(stringResource(R.string.profiles_hint), style = MaterialTheme.typography.bodySmall)
                for (profile in profiles.all) {
                    val name = profileName(profile)
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(name, Modifier.weight(1f), style = MaterialTheme.typography.titleMedium)
                        val renameTitle = stringResource(R.string.profile_rename)
                        TextButton(onClick = {
                            naming = Naming(renameTitle, name) { store.rename(profile.id, it) }
                        }) { Text(renameTitle) }
                        if (profile.id != ProfileStore.DEFAULT_PROFILE) {
                            TextButton(onClick = { deleting = profile }) { Text(stringResource(R.string.delete)) }
                        }
                    }
                }
                val addTitle = stringResource(R.string.profile_add)
                OutlinedButton(onClick = {
                    naming = Naming(addTitle, "") { store.add(it) }
                }) { Text(addTitle) }

                Text(stringResource(R.string.profile_networks), style = MaterialTheme.typography.titleLarge)
                Text(stringResource(R.string.profile_networks_hint), style = MaterialTheme.typography.bodySmall)
                WifiNameProblem()
                val assignments = profiles.assignments
                fun assignWifi(name: String) {
                    assigning = Assigning(name, assignments.wifis[name], name) { store.assignWifi(name, it) }
                }
                for ((name, id) in assignments.wifis.entries.sortedBy { it.key.lowercase() }) {
                    Assignment(stringResource(R.string.place_wifi, name), nameOf(id)) { assignWifi(name) }
                }
                val otherWifi = stringResource(R.string.place_other_wifi)
                Assignment(otherWifi, nameOf(assignments.otherWifi)) {
                    assigning = Assigning(otherWifi, assignments.otherWifi) { store.assignOtherWifi(it) }
                }
                val mobile = stringResource(R.string.place_mobile)
                Assignment(mobile, nameOf(assignments.mobile)) {
                    assigning = Assigning(mobile, assignments.mobile) { store.assignMobile(it) }
                }
                val here = (currentPlace() as? Place.Wifi)?.name
                if (here != null && here !in assignments.wifis) {
                    Button(onClick = { assignWifi(here) }) { Text(stringResource(R.string.wifi_remember, here)) }
                }
                val wifiTitle = stringResource(R.string.wifi_by_name)
                OutlinedButton(onClick = {
                    naming = Naming(wifiTitle, "", stringResourceHint = R.string.wifi_by_name_hint) { assignWifi(it) }
                }) { Text(wifiTitle) }
                TextButton(onClick = onClose) { Text(stringResource(R.string.close)) }
            }
        }
    }

    assigning?.let { current ->
        AlertDialog(
            onDismissRequest = { assigning = null },
            title = { Text(current.title) },
            text = {
                Column(Modifier.selectableGroup().verticalScroll(rememberScrollState())) {
                    for (profile in profiles.all) {
                        Choice(profileName(profile), "", profile.id == current.current, {
                            current.assign(profile.id)
                            assigning = null
                            assignmentsChanged()
                        })
                    }
                }
            },
            confirmButton = { TextButton(onClick = { assigning = null }) { Text(stringResource(R.string.cancel)) } },
            dismissButton = {
                if (current.wifi != null && current.current != null) {
                    TextButton(onClick = {
                        store.assignWifi(current.wifi, null)
                        assigning = null
                        assignmentsChanged()
                    }) { Text(stringResource(R.string.wifi_forget)) }
                }
            },
        )
    }
    naming?.let { current -> NameDialog(current) { naming = null } }
    deleting?.let { profile ->
        AlertDialog(
            onDismissRequest = { deleting = null },
            title = { Text(stringResource(R.string.delete_question, profileName(profile))) },
            text = { Text(stringResource(R.string.profile_delete_detail)) },
            confirmButton = {
                TextButton(onClick = {
                    val inUse = store.active == profile.id
                    store.delete(profile.id)
                    deleting = null
                    if (inUse || store.automatic) VpnState.restart(context)
                }) { Text(stringResource(R.string.delete)) }
            },
            dismissButton = { TextButton(onClick = { deleting = null }) { Text(stringResource(R.string.cancel)) } },
        )
    }
}

@Composable
private fun Assignment(place: String, profile: String, onClick: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().clickable(onClick = onClick).padding(vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        Text(place, Modifier.weight(1f))
        Text(profile, color = MaterialTheme.colorScheme.primary)
    }
}

private class Naming(val title: String, val name: String, val stringResourceHint: Int? = null, val onSave: (String) -> Unit)

@Composable
private fun NameDialog(naming: Naming, onClose: () -> Unit) {
    var name by remember { mutableStateOf(naming.name) }
    AlertDialog(
        onDismissRequest = onClose,
        title = { Text(naming.title) },
        text = {
            OutlinedTextField(
                value = name,
                onValueChange = { name = it.take(MAX_NAME + 2) }, // Wi-Fi names have up to 32 characters
                label = { Text(stringResource(R.string.tunnel_name)) },
                supportingText = naming.stringResourceHint?.let { { Text(stringResource(it)) } },
                singleLine = true,
            )
        },
        confirmButton = {
            TextButton(enabled = name.isNotBlank(), onClick = {
                onClose()
                naming.onSave(name.trim())
            }) { Text(stringResource(R.string.save)) }
        },
        dismissButton = { TextButton(onClick = onClose) { Text(stringResource(R.string.cancel)) } },
    )
}

/** Follows the network while the screen is open, even if the VPN is off. */
@Composable
private fun currentPlace(): Place? {
    val context = LocalContext.current
    val problem = currentProblem()
    var place by remember { mutableStateOf<Place?>(null) }
    DisposableEffect(problem) {
        val watcher = PlaceWatcher(context, onPlace = { place = it })
        onDispose { watcher.stop() }
    }
    return place
}

/** The user can change permissions outside of the app at any time. */
@Composable
private fun currentProblem(): WifiNameProblem? {
    val context = LocalContext.current
    val problem by produceState(wifiNameProblem(context)) {
        while (true) {
            delay(1000)
            value = wifiNameProblem(context)
        }
    }
    return problem
}

/** Explains why the app cannot see the name of the Wi-Fi, and helps to change that. */
@Composable
internal fun WifiNameProblem() {
    val context = LocalContext.current
    val problem = currentProblem()
    var before by remember { mutableStateOf(problem) }
    LaunchedEffect(problem) {
        // Android only tells the name to those who ask again.
        if (problem != before && ProfileStore(context).automatic) VpnState.restart(context)
        before = problem
    }
    val request = rememberLauncherForActivityResult(RequestMultiplePermissions()) { results ->
        // Android stops asking after a few refusals. Then only the settings help.
        if (results.values.none { it }) {
            val settings = Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS)
            context.startActivity(settings.setData(Uri.fromParts("package", context.packageName, null)))
        }
    }
    if (problem == null) return
    Text(
        stringResource(
            when (problem) {
                WifiNameProblem.NO_LOCATION -> R.string.wifi_no_location
                WifiNameProblem.NOT_IN_BACKGROUND -> R.string.wifi_not_in_background
                WifiNameProblem.LOCATION_OFF -> R.string.wifi_location_off
            },
        ),
        color = MaterialTheme.colorScheme.error,
        style = MaterialTheme.typography.bodySmall,
    )
    OutlinedButton(onClick = {
        when (problem) {
            WifiNameProblem.NO_LOCATION -> request.launch(
                arrayOf(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION) +
                    // Later versions ignore the whole request if this is part of it.
                    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.R) arrayOf(Manifest.permission.ACCESS_BACKGROUND_LOCATION)
                    else emptyArray(),
            )
            WifiNameProblem.NOT_IN_BACKGROUND -> request.launch(arrayOf(Manifest.permission.ACCESS_BACKGROUND_LOCATION))
            WifiNameProblem.LOCATION_OFF -> context.startActivity(Intent(Settings.ACTION_LOCATION_SOURCE_SETTINGS))
        }
    }) { Text(stringResource(if (problem == WifiNameProblem.LOCATION_OFF) R.string.open_location_settings else R.string.allow)) }
}
