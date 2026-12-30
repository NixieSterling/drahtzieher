package io.github.nixiesterling.drahtzieher.data

import android.Manifest
import android.content.Context
import android.content.Intent
import android.content.pm.ApplicationInfo
import android.content.pm.PackageManager
import android.graphics.Bitmap
import androidx.core.graphics.drawable.toBitmap
import java.util.concurrent.ConcurrentHashMap

/** Name and icon of an app. [name] is null if Android does not know it. */
class AppInfo(val name: String?, val icon: Bitmap?, val packages: List<String> = emptyList())

/**
 * An app that may use the network. Android tells apps apart by UID, so [packages]
 * sharing one can only be handled together.
 */
class InstalledApp(val uid: Int, val name: String, val packages: List<String>, val system: Boolean) {
    fun matches(text: String): Boolean {
        val wanted = text.trim()
        return name.contains(wanted, ignoreCase = true) || packages.any { it.contains(wanted, ignoreCase = true) }
    }
}

/** Finds the app behind a UID and remembers it, because asking Android is slow. */
class AppDirectory(context: Context) {
    private val packages = context.packageManager
    private val ownPackage = context.packageName
    private val iconSize = (ICON_DP * context.resources.displayMetrics.density).toInt()
    private val known = ConcurrentHashMap<Int, AppInfo>()

    fun find(uid: Int): AppInfo = known.getOrPut(uid) { load(uid) }

    /** What [find] already knows, without asking Android. */
    fun cached(uid: Int): AppInfo? = known[uid]

    /** All apps that may use the network, by name. Slow, so not for the main thread. */
    fun installed(): List<InstalledApp> {
        val launcher = Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER)
        val launchable = packages.queryIntentActivities(launcher, 0).map { it.activityInfo.packageName }.toSet()
        return packages.getInstalledPackages(PackageManager.GET_PERMISSIONS)
            .filter { it.packageName != ownPackage && it.applicationInfo != null }
            .groupBy { it.applicationInfo!!.uid }
            .filterValues { group -> group.any { Manifest.permission.INTERNET in it.requestedPermissions.orEmpty() } }
            .map { (uid, group) ->
                val info = group.first().applicationInfo!!
                InstalledApp(
                    uid = uid,
                    name = if (group.size == 1) info.loadLabel(packages).toString() else find(uid).name.orEmpty(),
                    packages = group.map { it.packageName }.sorted(),
                    // Preinstalled apps that people open themselves, such as a browser, are not "system".
                    system = info.flags and ApplicationInfo.FLAG_SYSTEM != 0 && group.none { it.packageName in launchable },
                )
            }
            .sortedWith(compareBy(String.CASE_INSENSITIVE_ORDER) { it.name })
    }

    private fun load(uid: Int): AppInfo {
        if (uid < 0) return AppInfo(null, null)
        // System components often share one UID. None of their names would be right.
        val candidates = packages.getPackagesForUid(uid).orEmpty().sorted()
        val app = candidates.singleOrNull()?.let {
            runCatching { packages.getApplicationInfo(it, 0) }.getOrNull()
        }
        if (app == null) {
            val name = when (uid) {
                ROOT_UID -> "Android (root)"
                SYSTEM_UID -> "Android"
                DNS_UID -> "Android DNS"
                else -> packages.getNameForUid(uid)?.substringBefore(':') ?: "UID $uid"
            }
            return AppInfo(name, null, candidates)
        }
        val icon = runCatching { app.loadIcon(packages).toBitmap(iconSize, iconSize) }.getOrNull()
        return AppInfo(app.loadLabel(packages).toString(), icon, candidates)
    }

    private companion object {
        const val ICON_DP = 40
        const val ROOT_UID = 0
        const val SYSTEM_UID = 1000
        const val DNS_UID = 1051
    }
}
