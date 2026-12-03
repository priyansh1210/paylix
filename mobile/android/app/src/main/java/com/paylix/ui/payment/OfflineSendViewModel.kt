package com.paylix.ui.payment

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.paylix.data.db.TokenStore
import com.paylix.data.local.LocalBalanceStore
import com.paylix.data.local.OutboxStore
import com.paylix.data.local.OutboxVoucher
import com.paylix.security.KeystoreManager
import com.paylix.security.VoucherSigner
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch
import org.json.JSONObject
import java.util.UUID
import javax.inject.Inject

// ── UI state ──────────────────────────────────────────────────────────────────

data class ReceiverInfo(val wallet: String, val phone: String, val pubKey: String)

sealed class OfflineSendStep {
    object ChooseReceiver : OfflineSendStep()                 // scan receiver QR
    data class EnterAmount(val receiver: ReceiverInfo) : OfflineSendStep()
    data class Signed(val payloadJson: String, val voucherId: String, val amount: Long, val receiver: ReceiverInfo) : OfflineSendStep()
    data class Error(val prev: OfflineSendStep, val message: String) : OfflineSendStep()
}

data class OfflineSendUiState(
    val step: OfflineSendStep = OfflineSendStep.ChooseReceiver,
    val availableBase: Long = 0L,        // cached main_balance - outbox pending sum
    val offlineSlotsLeft: Int = 3,       // offline_quota - outbox pending count
)

@HiltViewModel
class OfflineSendViewModel @Inject constructor(
    private val outbox:       OutboxStore,
    private val localBalance: LocalBalanceStore,
    private val tokenStore:   TokenStore,
) : ViewModel() {

    companion object {
        const val MAX_AMOUNT_BASE_UNITS = 50_000L   // 500 LCU × 100
        const val QR_VALIDITY_SECONDS   = 60L
    }

    private val _state = MutableStateFlow(OfflineSendUiState())
    val state: StateFlow<OfflineSendUiState> = _state

    init { recomputeLimits() }

    private fun recomputeLimits() {
        val cached = localBalance.cachedMainBase().coerceAtLeast(0L)
        val available = (cached - outbox.pendingAmountSum()).coerceAtLeast(0L)
        val slotsLeft = (localBalance.offlineQuota() - outbox.pendingCount()).coerceAtLeast(0)
        _state.value = _state.value.copy(availableBase = available, offlineSlotsLeft = slotsLeft)
    }

    // Step 1 — receiver QR parsed from camera
    fun onReceiverScanned(rawJson: String) {
        try {
            val obj = JSONObject(rawJson)
            val wallet = obj.optString("w")
            val phone  = obj.optString("p")
            val pubKey = obj.optString("k")
            if (wallet.isBlank() || pubKey.isBlank()) {
                _state.value = _state.value.copy(step = OfflineSendStep.Error(OfflineSendStep.ChooseReceiver, "Not a Paylix wallet QR."))
                return
            }
            // Bind check: last 20 bytes of the pub key must equal the wallet address.
            // Prevents anyone from substituting a pub key while keeping the wallet.
            if (!walletBindsToPubKey(wallet, pubKey)) {
                _state.value = _state.value.copy(step = OfflineSendStep.Error(OfflineSendStep.ChooseReceiver, "Receiver QR is tampered (wallet doesn't match pub key)."))
                return
            }
            if (wallet.equals(tokenStore.getWallet(), ignoreCase = true)) {
                _state.value = _state.value.copy(step = OfflineSendStep.Error(OfflineSendStep.ChooseReceiver, "Can't pay yourself."))
                return
            }
            _state.value = _state.value.copy(step = OfflineSendStep.EnterAmount(ReceiverInfo(wallet, phone, pubKey)))
        } catch (e: Exception) {
            _state.value = _state.value.copy(step = OfflineSendStep.Error(OfflineSendStep.ChooseReceiver, "Couldn't read QR."))
        }
    }

    // Step 2 — user typed amount and tapped Pay
    fun pay(amountLcu: Double) {
        val s = _state.value.step
        if (s !is OfflineSendStep.EnterAmount) return
        val receiver = s.receiver
        viewModelScope.launch {
            try {
                recomputeLimits()
                val limits = _state.value
                val amountBase = (amountLcu * 100).toLong()
                when {
                    amountBase <= 0                       -> err(s, "Amount must be greater than 0.")
                    amountBase > MAX_AMOUNT_BASE_UNITS    -> err(s, "Offline cap is ${MAX_AMOUNT_BASE_UNITS / 100} LCU per voucher.")
                    limits.offlineSlotsLeft <= 0          -> err(s, "Sync online — you've used your 3 offline transactions.")
                    amountBase > limits.availableBase     -> err(s, "Insufficient balance available offline.")
                    else                                  -> issueOfflineVoucher(receiver, amountBase)
                }
            } catch (e: Exception) {
                err(s, e.message ?: "Couldn't sign voucher.")
            }
        }
    }

    fun reset() {
        recomputeLimits()
        _state.value = _state.value.copy(step = OfflineSendStep.ChooseReceiver)
    }

    private fun issueOfflineVoucher(receiver: ReceiverInfo, amountBase: Long) {
        val senderWallet = tokenStore.getWallet()
            ?: throw IllegalStateException("No wallet on this device — log in again")
        val senderPubKey = KeystoreManager.publicKeyHex()
            ?: throw IllegalStateException("Couldn't read device pub key")
        val id      = UUID.randomUUID().toString()
        val nonce   = outbox.maxNonce() + 1
        val nowSec  = System.currentTimeMillis() / 1000
        val expiry  = nowSec + QR_VALIDITY_SECONDS

        val sig = VoucherSigner.sign(id, senderWallet, receiver.wallet, amountBase, nonce, expiry)

        // QR payload — same field layout as the existing online voucher, plus
        // the sender's pub key so the receiver can verify offline.
        val payload = JSONObject()
            .put("id",  id)
            .put("s",   senderWallet)
            .put("r",   receiver.wallet)
            .put("a",   amountBase)
            .put("n",   nonce)
            .put("e",   expiry)
            .put("sig", sig)
            .put("k",   senderPubKey)
            .toString()

        outbox.add(
            OutboxVoucher(
                id              = id,
                sender          = senderWallet,
                receiver        = receiver.wallet,
                receiverPubKey  = receiver.pubKey,
                amount          = amountBase,
                nonce           = nonce,
                issuedAt        = System.currentTimeMillis(),
                expiry          = expiry,
                signature       = sig,
            )
        )
        recomputeLimits()
        _state.value = _state.value.copy(
            step = OfflineSendStep.Signed(payloadJson = payload, voucherId = id, amount = amountBase, receiver = receiver)
        )
    }

    private fun err(prev: OfflineSendStep, msg: String) {
        _state.value = _state.value.copy(step = OfflineSendStep.Error(prev, msg))
    }

    /** Bind check: address must equal last-20-bytes of the pub key encoding. */
    private fun walletBindsToPubKey(wallet: String, pubKeyHex: String): Boolean {
        val keyBytes = hexToBytes(pubKeyHex) ?: return false
        if (keyBytes.size < 20) return false
        val tail = keyBytes.copyOfRange(keyBytes.size - 20, keyBytes.size)
        val derivedAddr = "0x" + tail.joinToString("") { "%02x".format(it) }
        return derivedAddr.equals(wallet, ignoreCase = true)
    }

    private fun hexToBytes(h: String): ByteArray? {
        val s = h.removePrefix("0x")
        if (s.length % 2 != 0) return null
        return runCatching {
            ByteArray(s.length / 2) { i -> s.substring(i * 2, i * 2 + 2).toInt(16).toByte() }
        }.getOrNull()
    }
}
