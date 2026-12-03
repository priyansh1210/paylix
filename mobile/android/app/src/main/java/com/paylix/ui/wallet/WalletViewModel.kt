package com.paylix.ui.wallet

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.paylix.data.api.PaylixApi
import com.paylix.data.db.TokenStore
import com.paylix.data.local.InboxStore
import com.paylix.data.local.LocalBalanceStore
import com.paylix.data.local.OutboxStore
import com.paylix.data.local.SyncManager
import com.paylix.data.local.SyncSummary
import com.paylix.data.model.TransactionRecord
import com.paylix.data.model.WalletBalance
import com.paylix.security.KeystoreManager
import org.json.JSONObject
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch
import javax.inject.Inject

data class WalletUiState(
    val balance: WalletBalance = WalletBalance(0.0, 0.0),
    val history: List<TransactionRecord> = emptyList(),
    val walletAddress: String = "",
    val phone: String = "",
    // Local (offline-only) deltas, applied on top of the server-known balance.
    val localOutPendingLcu: Double = 0.0,  // sent but not yet synced
    val localInPendingLcu:  Double = 0.0,  // received but not yet synced
    val unsyncedCount: Int = 0,
    val isSyncing: Boolean = false,
    val syncResult: SyncSummary? = null,
    val offlineModeEnabled: Boolean = true,
    val isLoading: Boolean = false,
    val error: String? = null
) {
    /** What we show as "Available" — server main minus what's locally pending out. */
    val effectiveMainLcu: Double get() = (balance.mainLcu - localOutPendingLcu).coerceAtLeast(0.0)
    /** Combined pending shown to the user: server pending + locally received pending. */
    val effectivePendingLcu: Double get() = balance.pendingLcu + localInPendingLcu
}

@HiltViewModel
class WalletViewModel @Inject constructor(
    private val api: PaylixApi,
    private val tokenStore: TokenStore,
    private val localBalance: LocalBalanceStore,
    private val outbox: OutboxStore,
    private val inbox:  InboxStore,
    private val syncManager: SyncManager,
) : ViewModel() {

    private val _state = MutableStateFlow(WalletUiState())
    val state: StateFlow<WalletUiState> = _state

    init {
        // Prefer the TokenStore copy, but fall back to deriving from the Keystore —
        // covers the case where the saved address is missing (e.g. logged in before
        // doLogin started persisting the wallet).
        val wallet = tokenStore.getWallet()?.takeIf { it.isNotBlank() }
            ?: KeystoreManager.walletAddress()
            ?: ""
        if (wallet.isNotBlank()) tokenStore.saveWallet(wallet)
        _state.value = _state.value.copy(
            walletAddress = wallet,
            phone         = tokenStore.getPhone().orEmpty(),
        )
        recomputeLocal()
        refresh()
    }

    fun refresh() {
        viewModelScope.launch {
            _state.value = _state.value.copy(isLoading = true)
            try {
                val balance = api.getBalance()
                val historyResp = api.getHistory()
                // Cache base-unit balance so offline issuance can balance-check.
                localBalance.setCachedMainBase((balance.mainLcu * 100).toLong())
                _state.value = _state.value.copy(
                    balance  = balance,
                    history  = historyResp["transactions"] ?: emptyList(),
                    isLoading = false,
                    error     = null
                )
                recomputeLocal()
            } catch (e: Exception) {
                _state.value = _state.value.copy(isLoading = false, error = e.message)
            }
        }
    }

    /**
     * Recomputes the locally-derived deltas so the UI always reflects the
     * latest outbox/inbox state — even right after issuing or accepting a
     * voucher without a network call.
     */
    fun recomputeLocal() {
        val outPending = outbox.pendingAmountSum() / 100.0
        val inPending  = inbox.pendingAmountSum() / 100.0
        val unsynced   = outbox.pendingCount() + inbox.pendingCount()
        _state.value = _state.value.copy(
            localOutPendingLcu = outPending,
            localInPendingLcu  = inPending,
            unsyncedCount      = unsynced,
        )
    }

    /**
     * Returns the compact JSON payload encoded into the "My Wallet" QR. Carries
     * everything a sender needs to construct an offline voucher: the receiver's
     * wallet address (for the voucher.r field), phone (display), and device
     * public key (so the receiver can verify offline-signed payment QRs by
     * deriving last-20-bytes(pubkey) == voucher.r — proves pubkey isn't forged).
     */
    fun receiveQrPayload(): String {
        val pubKey = KeystoreManager.publicKeyHex().orEmpty()
        return JSONObject()
            .put("w", state.value.walletAddress)
            .put("p", state.value.phone)
            .put("k", pubKey)
            .toString()
    }

    fun sync() {
        viewModelScope.launch {
            try {
                api.sync()
                refresh()
            } catch (e: Exception) {
                _state.value = _state.value.copy(error = e.message)
            }
        }
    }

    /**
     * Upload any locally-issued and locally-received offline vouchers to the
     * backend. Server settles them (or rejects on conflict), then we re-pull
     * the server balance so the UI shows the consolidated state.
     */
    fun syncOffline() {
        viewModelScope.launch {
            _state.value = _state.value.copy(isSyncing = true, syncResult = null, error = null)
            try {
                val summary = syncManager.syncAll()
                _state.value = _state.value.copy(isSyncing = false, syncResult = summary)
                refresh() // pulls new server balance + recomputes local deltas
            } catch (e: Exception) {
                _state.value = _state.value.copy(isSyncing = false, error = e.message)
            }
        }
    }

    fun dismissSyncResult() {
        _state.value = _state.value.copy(syncResult = null)
    }
}
