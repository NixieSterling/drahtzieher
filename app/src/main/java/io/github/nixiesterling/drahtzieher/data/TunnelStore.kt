package io.github.nixiesterling.drahtzieher.data

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Log
import androidx.core.content.edit
import io.github.nixiesterling.drahtzieher.core.mobile.Mobile
import io.github.nixiesterling.drahtzieher.core.mobile.Setup
import io.github.nixiesterling.drahtzieher.core.mobile.TunnelInfo
import java.io.File
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

/** A stored tunnel. [info] is null if the file can no longer be read. */
data class Tunnel(val name: String, val info: TunnelInfo?)

/**
 * Keeps WireGuard configurations encrypted on the phone.
 *
 * The configurations contain private keys. They are encrypted with a key that
 * lives in the Android Keystore and cannot be read by any app, not even this one.
 */
class TunnelStore(context: Context, private val profile: Long = ProfileStore(context).active) {
    private val context = context.applicationContext
    private val directory = File(context.noBackupFilesDir, "tunnels").apply { mkdirs() }
    private val unfinished = File(context.noBackupFilesDir, "tunnel.tmp")
    private val preferences = context.getSharedPreferences("tunnels", Context.MODE_PRIVATE)

    /** The tunnel to use in the profile, or null for direct connections. */
    var selected: String?
        get() = selectedIn(profile)
        set(name) = select(profile, name)

    private fun selectedIn(profile: Long): String? {
        // The default profile keeps its choice where it was before there were profiles.
        val store = if (profile == ProfileStore.DEFAULT_PROFILE) preferences else context.profilePreferences(SELECTION, profile)
        return store.getString(SELECTED, null)
    }

    private fun select(profile: Long, name: String?) {
        val store = if (profile == ProfileStore.DEFAULT_PROFILE) preferences else context.profilePreferences(SELECTION, profile)
        store.edit { putString(SELECTED, name) }
    }

    private fun profiles() = ProfileStore(context).profiles.map { it.id }

    fun names(): List<String> = directory.list().orEmpty().sorted()

    fun list(): List<Tunnel> = names().map { name ->
        Tunnel(name, runCatching { Mobile.parseTunnel(config(name)) }.getOrNull())
    }

    fun exists(name: String) = File(directory, name).exists()

    /** Returns [name], with a number added if there already is such a tunnel. */
    fun unusedName(name: String): String =
        generateSequence(1) { it + 1 }.map { if (it == 1) name else "$name $it" }.first { !exists(it) }

    /** The tunnel that carries the tunnel [name], or null if it connects directly. */
    fun outer(name: String): String? = preferences.getString(OUTER + name, null)

    /** The tunnels that can carry [name] without going in circles. */
    fun possibleOuters(name: String?): List<String> =
        names().filter { it != name && (name == null || !isCircle(name, it, name, ::outer)) }

    /** Whether rules, other profiles or other tunnels need the tunnel [name]. */
    fun usedElsewhere(name: String) = names().any { outer(it) == name } ||
        profiles().any { name in RuleStore(context, it).tunnels() || it != profile && selectedIn(it) == name }

    /** The selected tunnel, those that rules use, and all that carry them. */
    fun needed(): Set<String> {
        val used = listOfNotNull(selected) + RuleStore(context, profile).tunnels().sorted()
        return used.flatMap { listOf(it) + carriers(it, ::outer) }.filter(::exists).toSet()
    }

    /**
     * Checks and stores a configuration. It takes the place of the tunnel
     * [original], which may have had another name, and connects through [outer].
     */
    fun save(name: String, config: String, original: String? = null, outer: String? = original?.let(::outer)) {
        Mobile.parseTunnel(config)
        require(name == tunnelName(name)) { "unsafe name" }
        require(name == original || !exists(name)) { "the name is taken" }
        require(!isCircle(name, outer, original, ::outer)) { "the tunnel would run through itself" }
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, key())
        // The name is part of the check, so files cannot be swapped unnoticed.
        cipher.updateAAD(name.toByteArray())
        // First into another file, so an interruption cannot destroy the old one.
        unfinished.writeBytes(cipher.iv + cipher.doFinal(config.toByteArray()))
        // Before the tunnel exists, so that it can never start without its outer one.
        preferences.edit(commit = true) { putString(OUTER + name, outer) }
        check(unfinished.renameTo(File(directory, name))) { "the phone could not store the file" }
        if (original != null && original != name) {
            for (id in profiles()) {
                if (selectedIn(id) == original) select(id, name)
                RuleStore(context, id).renameTunnel(original, name)
            }
            preferences.edit(commit = true) {
                for (inner in names()) if (outer(inner) == original) putString(OUTER + inner, name)
                remove(OUTER + original)
            }
            File(directory, original).delete()
        }
    }

    fun config(name: String): String {
        val data = File(directory, name).readBytes()
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, data, 0, IV_SIZE))
        cipher.updateAAD(name.toByteArray())
        return String(cipher.doFinal(data, IV_SIZE, data.size - IV_SIZE))
    }

    /** Prepares the tunnels [names] for the core. Leaves out those it cannot read. */
    fun setup(names: Collection<String>): Setup = Mobile.newSetup().also { setup ->
        for (name in names) {
            setup.setOuter(name, outer(name).orEmpty())
            runCatching { setup.addTunnel(name, config(name)) }.onFailure { Log.w("TunnelStore", "Skipped a tunnel", it) }
        }
        setup.select(selected.orEmpty())
    }

    /** Other profiles that use the tunnel keep doing so. They are blocked until the user changes them. */
    fun delete(name: String) {
        File(directory, name).delete()
        preferences.edit { remove(OUTER + name) }
        if (selected == name) selected = null
    }

    private fun key(): SecretKey {
        val keyStore = KeyStore.getInstance(KEYSTORE).apply { load(null) }
        (keyStore.getKey(KEY_ALIAS, null) as? SecretKey)?.let { return it }
        val purposes = KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT
        return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, KEYSTORE).run {
            init(
                KeyGenParameterSpec.Builder(KEY_ALIAS, purposes)
                    .setKeySize(256)
                    .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                    .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                    .build(),
            )
            generateKey()
        }
    }

    private companion object {
        const val SELECTED = "selected"
        const val SELECTION = "selection"
        const val OUTER = "outer:"
        const val KEYSTORE = "AndroidKeyStore"
        const val KEY_ALIAS = "tunnels"
        const val TRANSFORMATION = "AES/GCM/NoPadding"
        const val IV_SIZE = 12
    }
}

/** Turns user input into a safe name. Safe names stay the same. */
internal fun tunnelName(input: String): String = input
    .replace(Regex("[/\\\\\\p{C}]+"), "-")
    .trim(' ', '.', '-')
    .take(MAX_NAME_LENGTH)
    .dropLastWhile { it.isHighSurrogate() } // half of an emoji
    .trim(' ', '.', '-')
    .ifEmpty { "tunnel" }

/** Suggests "home" for the file "home.conf". */
internal fun nameFromFile(fileName: String): String = tunnelName(fileName.removeSuffix(".conf"))

/** Suggests the host of the first server, such as "vpn.example.com". */
internal fun nameFromEndpoint(endpoint: String): String =
    tunnelName(endpoint.substringBefore(',').substringBeforeLast(':').trim('[', ']'))

private const val MAX_NAME_LENGTH = 30
