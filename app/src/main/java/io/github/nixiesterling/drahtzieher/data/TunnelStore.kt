package io.github.nixiesterling.drahtzieher.data

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import androidx.core.content.edit
import io.github.nixiesterling.drahtzieher.core.mobile.Mobile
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
class TunnelStore(context: Context) {
    private val directory = File(context.noBackupFilesDir, "tunnels").apply { mkdirs() }
    private val preferences = context.getSharedPreferences("tunnels", Context.MODE_PRIVATE)

    /** The tunnel to use, or null for direct connections. */
    var selected: String?
        get() = preferences.getString(SELECTED, null)
        set(name) = preferences.edit { putString(SELECTED, name) }

    fun list(): List<Tunnel> = directory.list().orEmpty().sorted().map { name ->
        Tunnel(name, runCatching { Mobile.parseTunnel(config(name)) }.getOrNull())
    }

    /** Checks and stores a configuration. Returns the name it was stored under. */
    fun add(suggestedName: String, config: String): String {
        Mobile.parseTunnel(config)
        val base = tunnelName(suggestedName)
        val name = generateSequence(1) { it + 1 }
            .map { if (it == 1) base else "$base-$it" }
            .first { !File(directory, it).exists() }
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, key())
        // The name is part of the check, so files cannot be swapped unnoticed.
        cipher.updateAAD(name.toByteArray())
        File(directory, name).writeBytes(cipher.iv + cipher.doFinal(config.toByteArray()))
        return name
    }

    fun config(name: String): String {
        val data = File(directory, name).readBytes()
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, data, 0, IV_SIZE))
        cipher.updateAAD(name.toByteArray())
        return String(cipher.doFinal(data, IV_SIZE, data.size - IV_SIZE))
    }

    fun delete(name: String) {
        File(directory, name).delete()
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
        const val KEYSTORE = "AndroidKeyStore"
        const val KEY_ALIAS = "tunnels"
        const val TRANSFORMATION = "AES/GCM/NoPadding"
        const val IV_SIZE = 12
    }
}

/** Turns a file name such as "home.conf" into a safe name for a tunnel. */
internal fun tunnelName(fileName: String): String = fileName
    .removeSuffix(".conf")
    .replace(Regex("[^\\p{L}\\p{N}_-]+"), "-")
    .trim('-')
    .take(30)
    .ifEmpty { "tunnel" }
