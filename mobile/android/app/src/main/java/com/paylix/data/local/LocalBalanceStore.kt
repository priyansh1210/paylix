package com.paylix.data.local

import android.content.Context
import androidx.security.crypto.EncryptedSharedPreferences
import androidx.security.crypto.MasterKey
import dagger.hilt.android.qualifiers.ApplicationContext
import javax.inject.Inject
import javax.inject.Singleton

/**
 * Caches the last server-known main balance so offline issuance can do a
 * client-side balance check without hitting the network. Refreshed on every
 * successful /wallet/balance fetch. Combined with the OutboxStore's pending
 * sum, gives the user a live "available offline" figure.
 *
 *   available = cachedMainBase - outbox.pendingAmountSum()
 */
@Singleton
class LocalBalanceStore @Inject constructor(@ApplicationContext context: Context) {

    private val prefs = run {
        val masterKey = MasterKey.Builder(context)
            .setKeyScheme(MasterKey.KeyScheme.AES256_GCM)
            .build()
        EncryptedSharedPreferences.create(
            context,
            "paylix_local_balance",
            masterKey,
            EncryptedSharedPreferences.PrefKeyEncryptionScheme.AES256_SIV,
            EncryptedSharedPreferences.PrefValueEncryptionScheme.AES256_GCM,
        )
    }

    /** Last known server-side main_balance in base units. */
    fun cachedMainBase(): Long = prefs.getLong(KEY_MAIN, -1L)

    fun setCachedMainBase(value: Long) {
        prefs.edit().putLong(KEY_MAIN, value).apply()
    }

    /** Last known server-side offline_quota (default 3 if never synced). */
    fun offlineQuota(): Int = prefs.getInt(KEY_QUOTA, 3)

    fun setOfflineQuota(value: Int) {
        prefs.edit().putInt(KEY_QUOTA, value).apply()
    }

    companion object {
        private const val KEY_MAIN  = "cached_main_base"
        private const val KEY_QUOTA = "offline_quota"
    }
}
