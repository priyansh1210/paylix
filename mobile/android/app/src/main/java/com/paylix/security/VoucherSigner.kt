package com.paylix.security

import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.util.UUID

/**
 * Builds a deterministic digest of a voucher and signs it with the device's
 * Android Keystore key. The receiver and (later) the backend verify by hashing
 * the same canonical bytes and running ECDSA-verify against the sender's
 * registered public key.
 *
 * Canonical layout (80 bytes):
 *   [16] UUID raw bytes
 *   [20] sender wallet (hex-decoded, last 20 of the address)
 *   [20] receiver wallet
 *   [ 8] amount      (uint64 big-endian)
 *   [ 8] nonce       (uint64 big-endian)
 *   [ 8] expiry      (int64 unix seconds, big-endian)
 *
 * Keystore signs with SHA256withECDSA, so the digest is implicit — we pass the
 * canonical bytes to Signature.update() and let the JCE do SHA-256 internally.
 */
object VoucherSigner {

    fun canonicalBytes(
        id: String,
        sender: String,
        receiver: String,
        amount: Long,
        nonce: Long,
        expiry: Long,
    ): ByteArray {
        val buf = ByteBuffer.allocate(16 + 20 + 20 + 8 + 8 + 8).order(ByteOrder.BIG_ENDIAN)
        buf.put(uuidBytes(id))
        buf.put(addrBytes(sender))
        buf.put(addrBytes(receiver))
        buf.putLong(amount)
        buf.putLong(nonce)
        buf.putLong(expiry)
        return buf.array()
    }

    /** Returns hex-encoded DER signature. Caller embeds this in the QR JSON. */
    fun sign(
        id: String,
        sender: String,
        receiver: String,
        amount: Long,
        nonce: Long,
        expiry: Long,
    ): String {
        val canonical = canonicalBytes(id, sender, receiver, amount, nonce, expiry)
        val sig = KeystoreManager.sign(canonical)
        return sig.joinToString("") { "%02x".format(it) }
    }

    private fun uuidBytes(id: String): ByteArray {
        val u = UUID.fromString(id)
        return ByteBuffer.allocate(16).order(ByteOrder.BIG_ENDIAN)
            .putLong(u.mostSignificantBits)
            .putLong(u.leastSignificantBits)
            .array()
    }

    private fun addrBytes(addr: String): ByteArray {
        val hex = addr.removePrefix("0x").removePrefix("0X")
        val out = ByteArray(20)
        val padded = hex.padStart(40, '0').takeLast(40)
        for (i in 0 until 20) {
            out[i] = padded.substring(i * 2, i * 2 + 2).toInt(16).toByte()
        }
        return out
    }
}
