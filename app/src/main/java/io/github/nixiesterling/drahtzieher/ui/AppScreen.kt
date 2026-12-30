package io.github.nixiesterling.drahtzieher.ui

import androidx.annotation.DrawableRes
import androidx.annotation.StringRes
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Icon
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.stringResource
import io.github.nixiesterling.drahtzieher.R

private enum class Tab(@param:StringRes val title: Int, @param:DrawableRes val icon: Int) {
    VPN(R.string.tab_vpn, R.drawable.ic_vpn),
    ROUTING(R.string.tab_routing, R.drawable.ic_routing),
    LIVE(R.string.tab_live, R.drawable.ic_live),
    DNS(R.string.tab_dns, R.drawable.ic_dns),
    CAPTURE(R.string.tab_capture, R.drawable.ic_capture),
}

@Composable
fun AppScreen() {
    var tab by rememberSaveable { mutableStateOf(Tab.VPN) }
    Scaffold(
        bottomBar = {
            NavigationBar {
                for (item in Tab.entries) {
                    NavigationBarItem(
                        selected = tab == item,
                        onClick = { tab = item },
                        icon = { Icon(painterResource(item.icon), contentDescription = null) },
                        label = { Text(stringResource(item.title)) },
                    )
                }
            }
        },
    ) { insets ->
        val modifier = Modifier.fillMaxSize().padding(insets)
        when (tab) {
            Tab.VPN -> HomeScreen(modifier)
            Tab.ROUTING -> RoutingScreen(modifier)
            Tab.LIVE -> LiveScreen(modifier)
            Tab.DNS -> DnsScreen(modifier)
            Tab.CAPTURE -> CaptureScreen(modifier)
        }
    }
}
