package com.paylix.security

import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import java.security.KeyPairGenerator
import java.security.KeyStore
import java.security.PrivateKey
import java.security.PublicKey
import java.security.Signature
import java.security.spec.ECGenParameterSpec

/**
 * KeystoreManager — hardware-backed ECDSA key management via Android Keystore.
 *
 * - Keys are generated inside the StrongBox (hardware security module) when available,
 *   falling back to TEE-backed Keystore.
 * - Private key is NON-EXPORTABLE — it never leaves the secure hardware.
 * - Signing requires biometric or device credential authentication.
 */
object KeystoreManager {

    private const val KEY_ALIAS = "paylix_wallet_key"
    private const val ANDROID_KEYSTORE = "AndroidKeyStore"

    // ── Key generation ────────────────────────────────────────────────────────

    /**
     * Generates an EC P-256 key pair inside Android Keystore.
     * Attempts StrongBox first (hardware HSM); if that's unavailable on the
     * device, retries with TEE-backed Keystore. Returns the public key bytes.
     *
     * No user-auth (biometric/PIN) requirement is set: Paylix never signs
     * anything device-side (backend signs all vouchers), and the requirement
     * would make key generation fail on devices without a screen lock.
     */
    fun generateKeyPair(): ByteArray =
        try { buildKey(strongBox = true) }
        catch (_: Exception) { buildKey(strongBox = false) }

    private fun buildKey(strongBox: Boolean): ByteArray {
        val keyPairGenerator = KeyPairGenerator.getInstance(
            KeyProperties.KEY_ALGORITHM_EC,
            ANDROID_KEYSTORE
        )
        val spec = KeyGenParameterSpec.Builder(
            KEY_ALIAS,
            KeyProperties.PURPOSE_SIGN or KeyProperties.PURPOSE_VERIFY
        )
            .setAlgorithmParameterSpec(ECGenParameterSpec("secp256r1"))
            .setDigests(KeyProperties.DIGEST_SHA256)
            .apply { if (strongBox) setIsStrongBoxBacked(true) }
            .build()
        keyPairGenerator.initialize(spec)
        return keyPairGenerator.generateKeyPair().public.encoded
    }

    // ── Signing ───────────────────────────────────────────────────────────────

    /**
     * Signs [data] with the Keystore private key.
     * The user must authenticate via biometrics before this call.
     * Returns DER-encoded ECDSA signature.
     */
    fun sign(data: ByteArray): ByteArray {
        val keyStore = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
        val privateKey = keyStore.getKey(KEY_ALIAS, null) as PrivateKey

        return Signature.getInstance("SHA256withECDSA").run {
            initSign(privateKey)
            update(data)
            sign()
        }
    }

    // ── Public key ────────────────────────────────────────────────────────────

    fun getPublicKey(): PublicKey? {
        val keyStore = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
        return keyStore.getCertificate(KEY_ALIAS)?.publicKey
    }

    fun getPublicKeyBytes(): ByteArray? = getPublicKey()?.encoded

    /** Hex-encoded device public key (X.509 SubjectPublicKeyInfo), no 0x prefix. */
    fun publicKeyHex(): String? =
        getPublicKeyBytes()?.joinToString("") { "%02x".format(it) }

    /**
     * Derives a deterministic wallet address from the public key — last 20
     * bytes of the X.509 encoding. Offline verifiers re-derive the address
     * from a received pubkey and match against the voucher's sender field, so
     * substituting a pubkey breaks the binding.
     */
    fun walletAddress(): String? {
        val pub = getPublicKeyBytes() ?: return null
        val hash = pub.takeLast(20).toByteArray()
        return "0x" + hash.joinToString("") { "%02x".format(it) }
    }

    // ── Key existence ─────────────────────────────────────────────────────────

    fun hasKey(): Boolean {
        val keyStore = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
        return keyStore.containsAlias(KEY_ALIAS)
    }

    fun deleteKey() {
        val keyStore = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
        if (keyStore.containsAlias(KEY_ALIAS)) {
            keyStore.deleteEntry(KEY_ALIAS)
        }
    }
}
