package io.github.nixiesterling.drahtzieher.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import io.github.nixiesterling.drahtzieher.R
import io.github.nixiesterling.drahtzieher.data.Place
import io.github.nixiesterling.drahtzieher.data.Profile
import io.github.nixiesterling.drahtzieher.data.ProfileStore
import io.github.nixiesterling.drahtzieher.data.WifiSecurity
import io.github.nixiesterling.drahtzieher.vpn.VpnState

/** What the UI needs to know about profiles. It is read again after each change. */
class Profiles(store: ProfileStore) {
    val all = store.profiles
    val active = all.find { it.id == store.active } ?: all.first()
    val automatic = store.automatic
    val assignments = store.assignments
}

@Composable
fun rememberProfiles(): Profiles {
    val context = LocalContext.current
    val version by ProfileStore.version.collectAsState()
    return remember(version) { Profiles(ProfileStore(context)) }
}

@Composable
fun profileName(profile: Profile) = profile.name.ifEmpty { stringResource(R.string.profile_default) }

/** Lets the user choose a profile, or leave that to the network. */
@Composable
fun ProfileSection(profiles: Profiles) {
    val context = LocalContext.current
    val store = remember { ProfileStore(context) }
    val place by VpnState.place.collectAsState()
    var managing by rememberSaveable { mutableStateOf(false) }

    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(stringResource(R.string.profile), style = MaterialTheme.typography.titleMedium)
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            FilterChip(
                selected = profiles.automatic,
                onClick = {
                    store.automatic = true
                    VpnState.restart(context)
                },
                label = { Text(stringResource(R.string.profile_automatic)) },
            )
            for (profile in profiles.all) key(profile.id) {
                FilterChip(
                    selected = !profiles.automatic && profile == profiles.active,
                    onClick = {
                        store.automatic = false
                        if (store.active != profile.id) {
                            store.active = profile.id
                            VpnState.restart(context)
                        }
                    },
                    label = { Text(profileName(profile)) },
                )
            }
            TextButton(onClick = { managing = true }) { Text(stringResource(R.string.profile_manage)) }
        }
        if (profiles.automatic) {
            val current = place
            Text(
                if (current == null) stringResource(R.string.profile_now, profileName(profiles.active))
                else stringResource(R.string.profile_now_because, profileName(profiles.active), placeName(current)),
                style = MaterialTheme.typography.bodySmall,
            )
            // Without remembered networks, their names do not matter.
            if (profiles.assignments.wifis.isNotEmpty()) WifiNameProblem()
        }
    }
    if (managing) ProfileManager(profiles) { managing = false }
}

@Composable
internal fun placeName(place: Place) = when (place) {
    is Place.Wifi -> place.name?.let {
        stringResource(
            when (place.security) {
                WifiSecurity.PROTECTED -> R.string.place_wifi
                WifiSecurity.UNPROTECTED -> R.string.place_unprotected_wifi
                WifiSecurity.UNKNOWN -> R.string.place_unchecked_wifi
            },
            it,
        )
    } ?: stringResource(R.string.place_unknown_wifi)
    Place.Mobile -> stringResource(R.string.place_mobile)
}
