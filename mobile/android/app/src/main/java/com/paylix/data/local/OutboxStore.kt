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
 * Persists vouchers issued locally (offline-signed by this device, awaiting
 * upload to the backend). Stored in EncryptedSharedPreferences so they
 * survive app restarts but never leave the device unencrypted.
 *
 * `pending` entries count against the offline_used quota. When the sync layer
 * (Phase 4) uploads them, status becomes `uploaded`. If a voucher expires
 * unscanned, the Cancel flow flips it to `cancelled`.
 */
@Serializable
data class OutboxVoucher(
    val id:        String,
    val sender:    String,   // sender wallet (this device)
    val receiver:  String,   // receiver wallet (from scanned receive-QR)
    val receiverPubKey: String, // hex; remembered for sync upload + audit
    val amount:    Long,     // base units
    val nonce:     Long,
    val issuedAt:  Long,     // unix ms
    val expiry:    Long,     // unix seconds (matches voucher.expiry on the wire)
    val signature: String,   // hex DER ECDSA sig over the canonical bytes
    val status:    String = STATUS_PENDING,
) {
    companion object {
        const val STATUS_PENDING   = "pending"
        const val STATUS_UPLOADED  = "uploaded"
        const val STATUS_CANCELLED = "cancelled"
    }
}

@Singleton
class OutboxStore @Inject constructor(@ApplicationContext context: Context) {

    private val json = Json { ignoreUnknownKeys = true; encodeDefaults = true }
    private val prefs = run {
        val masterKey = MasterKey.Builder(context)
            .setKeyScheme(MasterKey.KeyScheme.AES256_GCM)
            .build()
        EncryptedSharedPreferences.create(
            context,
            "paylix_outbox",
            masterKey,
            EncryptedSharedPreferences.PrefKeyEncryptionScheme.AES256_SIV,
            EncryptedSharedPreferences.PrefValueEncryptionScheme.AES256_GCM,
        )
    }

    fun all(): List<OutboxVoucher> {
        val raw = prefs.getString(KEY_ALL, null) ?: return emptyList()
        return runCatching { json.decodeFromString<List<OutboxVoucher>>(raw) }.getOrDefault(emptyList())
    }

    /** Count of vouchers still consuming offline quota. */
    fun pendingCount(): Int = all().count { it.status == OutboxVoucher.STATUS_PENDING }

    /** Sum of amounts that have been deducted locally but not yet uploaded. */
    fun pendingAmountSum(): Long =
        all().filter { it.status == OutboxVoucher.STATUS_PENDING }.sumOf { it.amount }

    /** Highest nonce we've ever assigned, for monotonic allocation. */
    fun maxNonce(): Long = all().maxOfOrNull { it.nonce } ?: 0L

    fun add(v: OutboxVoucher) {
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

    private fun save(list: List<OutboxVoucher>) {
        prefs.edit().putString(KEY_ALL, json.encodeToString(list)).apply()
    }

    companion object {
        private const val KEY_ALL = "outbox_vouchers"
    }
}
