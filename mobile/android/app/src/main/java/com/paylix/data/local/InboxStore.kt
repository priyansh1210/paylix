package com.paylix.data.local

import android.content.Context
import androidx.security.crypto.EncryptedSharedPreferences
import androidx.security.crypto.MasterKey
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import javax.inject.Inject
import javax.inject.Singleton

/**
 * Persists vouchers this device received and verified offline, awaiting
 * upload to the backend for server-side settlement.
 *
 * pending  — scanned + locally verified, not yet uploaded. Counts as
 *            "pending wallet" balance in the UI.
 * uploaded — successfully synced; the server credited pending_balance.
 * rejected — server rejected at sync (double-spend, expired, etc.).
 */
@Serializable
data class InboxVoucher(
    val id:        String,
    val sender:    String,
    val senderPubKey: String, // hex; needed for the eventual sync upload audit
    val receiver:  String,    // this device's wallet
    val amount:    Long,
    val nonce:     Long,
    val expiry:    Long,      // unix seconds (scan window)
    val signature: String,    // hex DER from sender device
    val receivedAt: Long,     // unix ms
    val status:    String = STATUS_PENDING,
) {
    companion object {
        const val STATUS_PENDING  = "pending"
        const val STATUS_UPLOADED = "uploaded"
        const val STATUS_REJECTED = "rejected"
    }
}

@Singleton
class InboxStore @Inject constructor(@ApplicationContext context: Context) {

    private val json = Json { ignoreUnknownKeys = true; encodeDefaults = true }
    private val prefs = run {
        val masterKey = MasterKey.Builder(context)
            .setKeyScheme(MasterKey.KeyScheme.AES256_GCM)
            .build()
        EncryptedSharedPreferences.create(
            context,
            "paylix_inbox",
            masterKey,
            EncryptedSharedPreferences.PrefKeyEncryptionScheme.AES256_SIV,
            EncryptedSharedPreferences.PrefValueEncryptionScheme.AES256_GCM,
        )
    }

    fun all(): List<InboxVoucher> {
        val raw = prefs.getString(KEY_ALL, null) ?: return emptyList()
        return runCatching { json.decodeFromString<List<InboxVoucher>>(raw) }.getOrDefault(emptyList())
    }

    fun pendingCount(): Int = all().count { it.status == InboxVoucher.STATUS_PENDING }

    fun pendingAmountSum(): Long =
        all().filter { it.status == InboxVoucher.STATUS_PENDING }.sumOf { it.amount }

    fun has(id: String): Boolean = all().any { it.id == id }

    fun add(v: InboxVoucher) {
        if (has(v.id)) return // replay protection
        val list = all().toMutableList().apply { add(v) }
        save(list)
    }

    fun updateStatus(id: String, newStatus: String) {
        val list = all().map { if (it.id == id) it.copy(status = newStatus) else it }
        save(list)
    }

    fun clear() {
        prefs.edit().remove(KEY_ALL).apply()
    }

    private fun save(list: List<InboxVoucher>) {
        prefs.edit().putString(KEY_ALL, json.encodeToString(list)).apply()
    }

    companion object {
        private const val KEY_ALL = "inbox_vouchers"
    }
}
