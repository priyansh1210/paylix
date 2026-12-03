package com.paylix.security

import java.security.KeyFactory
import java.security.Signature
import java.security.spec.X509EncodedKeySpec

/**
 * Verifies an offline-signed voucher locally — no network, no backend.
 * Mirrors [VoucherSigner] exactly so a signature produced on one device can
 * be verified on another. The sender's public key arrives embedded in the
 * payment QR (field `k`); the receiver also checks that
 *   last-20-bytes(pubKey) == voucher.sender
 * which mathematically binds the pubKey to the on-the-wire wallet address.
 */
object VoucherVerifier {

    /** Verify the canonical digest signed by [senderPubKeyHex]. */
    fun verify(
        id: String,
        sender: String,
        receiver: String,
        amount: Long,
        nonce: Long,
        expiry: Long,
        senderPubKeyHex: String,
        signatureHex: String,
    ): Boolean {
        val canonical = VoucherSigner.canonicalBytes(id, sender, receiver, amount, nonce, expiry)
        val pubBytes  = hexToBytes(senderPubKeyHex) ?: return false
        val sigBytes  = hexToBytes(signatureHex)    ?: return false
        return try {
            val keyFactory = KeyFactory.getInstance("EC")
            val pubKey = keyFactory.generatePublic(X509EncodedKeySpec(pubBytes))
            Signature.getInstance("SHA256withECDSA").run {
                initVerify(pubKey)
                update(canonical)
                verify(sigBytes)
            }
        } catch (_: Exception) {
            false
        }
    }

    /** address must equal last-20-bytes(pubKey) — same derivation [KeystoreManager] uses. */
    fun addressBindsToPubKey(address: String, pubKeyHex: String): Boolean {
        val bytes = hexToBytes(pubKeyHex) ?: return false
        if (bytes.size < 20) return false
        val tail = bytes.copyOfRange(bytes.size - 20, bytes.size)
        val derived = "0x" + tail.joinToString("") { "%02x".format(it) }
        return derived.equals(address, ignoreCase = true)
    }

    private fun hexToBytes(h: String): ByteArray? {
        val s = h.removePrefix("0x")
        if (s.length % 2 != 0) return null
        return runCatching {
            ByteArray(s.length / 2) { i -> s.substring(i * 2, i * 2 + 2).toInt(16).toByte() }
        }.getOrNull()
    }
}
