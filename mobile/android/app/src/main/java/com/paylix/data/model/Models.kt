package com.paylix.data.model

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

/**
 * Compact voucher format. This is what gets encoded into the QR code AND what
 * the receiver POSTs to /voucher/credit-pending. Fields use single-letter
 * names to keep the QR small. Matches backend's QRVoucher struct.
 */
@Serializable
data class Voucher(
    val id: String,
    @SerialName("s") val sender: String,
    @SerialName("r") val receiver: String,
    @SerialName("a") val amount: Long,      // LCU base units (2 decimals)
    @SerialName("n") val nonce: Long,
    @SerialName("e") val expiry: Long,      // Unix timestamp
    @SerialName("sig") val signature: String,
) {
    val displayAmount: String get() = "%.2f LCU".format(amount / 100.0)
    val isExpired: Boolean get() = System.currentTimeMillis() / 1000 > expiry
}

/**
 * Long-form response from POST /voucher/issue. Has all fields un-abbreviated
 * plus an embedded `qr_payload` string (the compact JSON the sender shows as
 * a QR code, byte-for-byte identical to what the receiver will scan). Matches
 * backend's Voucher struct.
 */
@Serializable
data class VoucherIssueResponse(
    val id:        String,
    val sender:    String,
    val receiver:  String,
    val amount:    Long,
    val nonce:     Long,
    val expiry:    String,         // RFC3339 timestamp ("2026-05-21T11:00:30+05:30")
    val signature: String,
    @SerialName("qr_payload") val qrPayload: String,
) {
    val displayAmount: String get() = "%.2f LCU".format(amount / 100.0)
}

@Serializable
data class WalletBalance(
    @SerialName("main_lcu") val mainLcu: Double,
    @SerialName("pending_lcu") val pendingLcu: Double
)

@Serializable
data class TransactionRecord(
    val id: String,
    val type: String,
    val amount: Long,
    val counterparty: String,
    @SerialName("tx_hash") val txHash: String = "",
    val status: String,
    @SerialName("created_at") val createdAt: String
)

@Serializable
data class AuthResponse(val token: String)

@Serializable
data class RegisterResponse(
    @SerialName("user_id") val userId: String,
    val token: String,
    @SerialName("initial_balance_lcu") val initialBalance: Int
)

@Serializable
data class VoucherIssueRequest(
    @SerialName("receiver_phone")  val receiverPhone:  String? = null,
    @SerialName("receiver_wallet") val receiverWallet: String? = null,
    val amount: Long,
)

@Serializable
data class VoucherCancelRequest(@SerialName("voucher_id") val voucherId: String)

@Serializable
data class SyncVoucherPayload(
    val id:  String,
    val s:   String,
    val r:   String,
    val a:   Long,
    val n:   Long,
    val e:   Long,
    val sig: String,
    val k:   String,
)

@Serializable
data class SyncUploadRequest(val vouchers: List<SyncVoucherPayload>)

@Serializable
data class SyncUploadResponse(val results: List<SyncResultItem>)

@Serializable
data class SyncResultItem(
    val id:     String,
    val status: String,
    val detail: String = "",
)

@Serializable
data class SendOtpRequest(val phone: String)

@Serializable
data class LoginRequest(
    val phone: String,
    val otp: String,
    @SerialName("device_id") val deviceId: String
)

@Serializable
data class RegisterRequest(
    val name: String,
    val phone: String,
    val email: String,
    @SerialName("wallet_address") val walletAddress: String,
    @SerialName("pub_key")        val pubKey: String,
    @SerialName("device_id")      val deviceId: String,
    val otp: String,
    val platform: String = "android"
)

@Serializable
data class AttestRequest(
    @SerialName("attestation_ok") val attestationOk: Boolean,
    val reason: String = ""
)

@Serializable
data class GenericResponse(val message: String)
