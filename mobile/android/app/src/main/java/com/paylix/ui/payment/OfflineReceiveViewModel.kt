package com.paylix.ui.payment

import androidx.lifecycle.ViewModel
import com.paylix.data.db.TokenStore
import com.paylix.data.local.InboxStore
import com.paylix.data.local.InboxVoucher
import com.paylix.security.VoucherVerifier
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import org.json.JSONObject
import javax.inject.Inject

// ── UI state ──────────────────────────────────────────────────────────────────

data class IncomingVoucher(
    val id: String,
    val sender: String,
    val senderPubKey: String,
    val receiver: String,
    val amount: Long,
    val nonce: Long,
    val expiry: Long,
    val signature: String,
)

sealed class OfflineReceiveStep {
    object Scanning : OfflineReceiveStep()
    data class Confirm(val v: IncomingVoucher) : OfflineReceiveStep()
    data class Accepted(val v: IncomingVoucher) : OfflineReceiveStep()
    data class Error(val message: String) : OfflineReceiveStep()
}

@HiltViewModel
class OfflineReceiveViewModel @Inject constructor(
    private val inbox: InboxStore,
    private val tokenStore: TokenStore,
) : ViewModel() {

    private val _step = MutableStateFlow<OfflineReceiveStep>(OfflineReceiveStep.Scanning)
    val step: StateFlow<OfflineReceiveStep> = _step

    fun onQrScanned(payload: String) {
        try {
            val v = parsePayload(payload)
            val ownWallet = tokenStore.getWallet()
                ?: return fail("Not signed in.")

            when {
                !v.receiver.equals(ownWallet, ignoreCase = true) ->
                    fail("This payment is for someone else.")

                System.currentTimeMillis() / 1000 > v.expiry ->
                    fail("QR expired — ask the sender to generate a new one.")

                !VoucherVerifier.addressBindsToPubKey(v.sender, v.senderPubKey) ->
                    fail("Sender QR is tampered (wallet doesn't match pub key).")

                !VoucherVerifier.verify(
                    v.id, v.sender, v.receiver, v.amount, v.nonce, v.expiry,
                    v.senderPubKey, v.signature,
                ) -> fail("Signature does not verify — possible forgery.")

                inbox.has(v.id) ->
                    fail("This QR was already accepted on this device.")

                else -> _step.value = OfflineReceiveStep.Confirm(v)
            }
        } catch (_: Exception) {
            fail("Couldn't read the payment QR.")
        }
    }

    fun accept(v: IncomingVoucher) {
        inbox.add(
            InboxVoucher(
                id            = v.id,
                sender        = v.sender,
                senderPubKey  = v.senderPubKey,
                receiver      = v.receiver,
                amount        = v.amount,
                nonce         = v.nonce,
                expiry        = v.expiry,
                signature     = v.signature,
                receivedAt    = System.currentTimeMillis(),
            )
        )
        _step.value = OfflineReceiveStep.Accepted(v)
    }

    fun reset() { _step.value = OfflineReceiveStep.Scanning }

    private fun fail(msg: String) { _step.value = OfflineReceiveStep.Error(msg) }

    private fun parsePayload(payload: String): IncomingVoucher {
        val o = JSONObject(payload)
        return IncomingVoucher(
            id           = o.getString("id"),
            sender       = o.getString("s"),
            senderPubKey = o.getString("k"),
            receiver     = o.getString("r"),
            amount       = o.getLong("a"),
            nonce        = o.getLong("n"),
            expiry       = o.getLong("e"),
            signature    = o.getString("sig"),
        )
    }
}
