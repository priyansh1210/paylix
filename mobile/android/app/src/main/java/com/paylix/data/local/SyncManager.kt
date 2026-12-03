package com.paylix.data.local

import com.paylix.data.api.PaylixApi
import com.paylix.data.model.SyncUploadRequest
import com.paylix.data.model.SyncVoucherPayload
import com.paylix.security.KeystoreManager
import javax.inject.Inject
import javax.inject.Singleton

data class SyncSummary(
    val settled:       Int,
    val rejected:      Int,
    val alreadySynced: Int,
    val errors:        List<String> = emptyList(),
) {
    val total: Int get() = settled + rejected + alreadySynced
}

/**
 * Uploads accumulated offline vouchers (both as sender and as receiver) to the
 * backend. The backend verifies device signatures, settles DB balances, and
 * fires the on-chain redeem asynchronously. Per-voucher response statuses are
 * applied back onto the local outbox/inbox so the UI reflects what's now
 * synced vs still pending.
 */
@Singleton
class SyncManager @Inject constructor(
    private val api:    PaylixApi,
    private val outbox: OutboxStore,
    private val inbox:  InboxStore,
) {

    suspend fun syncAll(): SyncSummary {
        val outboxPending = outbox.all().filter { it.status == OutboxVoucher.STATUS_PENDING }
        val inboxPending  = inbox.all().filter  { it.status == InboxVoucher.STATUS_PENDING }
        if (outboxPending.isEmpty() && inboxPending.isEmpty()) {
            return SyncSummary(0, 0, 0)
        }

        val myPubKey = KeystoreManager.publicKeyHex().orEmpty()

        val payloads = buildList {
            outboxPending.forEach {
                add(SyncVoucherPayload(
                    id  = it.id,
                    s   = it.sender,
                    r   = it.receiver,
                    a   = it.amount,
                    n   = it.nonce,
                    e   = it.expiry,
                    sig = it.signature,
                    k   = myPubKey,                 // we are the sender here
                ))
            }
            inboxPending.forEach {
                add(SyncVoucherPayload(
                    id  = it.id,
                    s   = it.sender,
                    r   = it.receiver,
                    a   = it.amount,
                    n   = it.nonce,
                    e   = it.expiry,
                    sig = it.signature,
                    k   = it.senderPubKey,          // sender's pubkey captured at scan time
                ))
            }
        }

        val resp = api.syncUpload(SyncUploadRequest(payloads))

        var settled = 0; var rejected = 0; var alreadySynced = 0
        val errors = mutableListOf<String>()
        val outboxIds = outboxPending.map { it.id }.toSet()
        val inboxIds  = inboxPending.map  { it.id }.toSet()

        for (r in resp.results) {
            when (r.status) {
                "settled" -> {
                    if (r.id in outboxIds) outbox.updateStatus(r.id, OutboxVoucher.STATUS_UPLOADED)
                    if (r.id in inboxIds)  inbox.updateStatus (r.id, InboxVoucher.STATUS_UPLOADED)
                    settled++
                }
                "already_synced" -> {
                    if (r.id in outboxIds) outbox.updateStatus(r.id, OutboxVoucher.STATUS_UPLOADED)
                    if (r.id in inboxIds)  inbox.updateStatus (r.id, InboxVoucher.STATUS_UPLOADED)
                    alreadySynced++
                }
                else -> {
                    // double_spend / invalid_signature / unknown_sender / insufficient_funds / …
                    if (r.id in outboxIds) outbox.updateStatus(r.id, OutboxVoucher.STATUS_CANCELLED)
                    if (r.id in inboxIds)  inbox.updateStatus (r.id, InboxVoucher.STATUS_REJECTED)
                    rejected++
                    errors += "${r.id.take(8)}…: ${r.status}${if (r.detail.isNotBlank()) " — ${r.detail}" else ""}"
                }
            }
        }
        return SyncSummary(settled, rejected, alreadySynced, errors)
    }
}
