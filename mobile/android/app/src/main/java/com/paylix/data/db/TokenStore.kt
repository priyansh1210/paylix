package com.paylix.data.db

import android.content.Context
import androidx.security.crypto.EncryptedSharedPreferences
import androidx.security.crypto.MasterKey
import dagger.hilt.android.qualifiers.ApplicationContext
import javax.inject.Inject
import javax.inject.Singleton

/**
 * Stores JWT token and wallet address in Android EncryptedSharedPreferences.
 * Data is encrypted with AES-256-GCM using a key stored in the Android Keystore.
 */
@Singleton
class TokenStore @Inject constructor(@ApplicationContext context: Context) {

    private val prefs = try {
        val masterKey = MasterKey.Builder(context)
            .setKeyScheme(MasterKey.KeyScheme.AES256_GCM)
            .build()
        EncryptedSharedPreferences.create(
            context,
            "paylix_secure_prefs",
            masterKey,
            EncryptedSharedPreferences.PrefKeyEncryptionScheme.AES256_SIV,
            EncryptedSharedPreferences.PrefValueEncryptionScheme.AES256_GCM
        )
    } catch (e: Exception) {
        // Keystore corruption recovery: wipe the encrypted file and recreate
        context.deleteSharedPreferences("paylix_secure_prefs")
        val masterKey = MasterKey.Builder(context)
            .setKeyScheme(MasterKey.KeyScheme.AES256_GCM)
            .build()
        EncryptedSharedPreferences.create(
            context,
            "paylix_secure_prefs",
            masterKey,
            EncryptedSharedPreferences.PrefKeyEncryptionScheme.AES256_SIV,
            EncryptedSharedPreferences.PrefValueEncryptionScheme.AES256_GCM
        )
    }

    fun saveToken(token: String) = prefs.edit().putString(KEY_TOKEN, token).apply()
    fun getToken(): String? = prefs.getString(KEY_TOKEN, null)

    fun saveWallet(address: String) = prefs.edit().putString(KEY_WALLET, address).apply()
    fun getWallet(): String? = prefs.getString(KEY_WALLET, null)

    fun saveName(name: String) = prefs.edit().putString(KEY_NAME, name).apply()
    fun getName(): String? = prefs.getString(KEY_NAME, null)

    fun savePhone(phone: String) = prefs.edit().putString(KEY_PHONE, phone).apply()
    fun getPhone(): String? = prefs.getString(KEY_PHONE, null)

    fun isLoggedIn(): Boolean = getToken() != null

    fun clearAll() = prefs.edit().clear().apply()

    companion object {
        private const val KEY_TOKEN  = "jwt_token"
        private const val KEY_WALLET = "wallet_address"
        private const val KEY_NAME   = "user_name"
        private const val KEY_PHONE  = "user_phone"
    }
}
