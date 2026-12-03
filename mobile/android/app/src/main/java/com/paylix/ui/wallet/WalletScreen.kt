package com.paylix.ui.wallet

import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.graphics.asImageBitmap
import com.paylix.util.QRGenerator
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.hilt.navigation.compose.hiltViewModel
import com.paylix.data.model.TransactionRecord
import com.paylix.data.model.WalletBalance

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun WalletScreen(viewModel: WalletViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsState()
    var showReceiveQr by remember { mutableStateOf(false) }

    // Re-derive local deltas whenever the screen recomposes (covers returning
    // from Send/Receive screens which mutate the outbox/inbox).
    LaunchedEffect(Unit) { viewModel.recomputeLocal() }

    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text("Wallet") },
                actions = {
                    IconButton(onClick = { viewModel.refresh() }) {
                        Icon(Icons.Default.Refresh, contentDescription = "Refresh")
                    }
                }
            )
        }
    ) { padding ->
        LazyColumn(
            contentPadding = padding,
            verticalArrangement = Arrangement.spacedBy(16.dp),
            modifier = Modifier.fillMaxSize()
        ) {
            item { BalanceCard(mainLcu = state.effectiveMainLcu) }

            if (state.unsyncedCount > 0) {
                item {
                    UnsyncedBanner(
                        count    = state.unsyncedCount,
                        outLcu   = state.localOutPendingLcu,
                        inLcu    = state.localInPendingLcu,
                        syncing  = state.isSyncing,
                        onSync   = viewModel::syncOffline,
                    )
                }
            }

            state.syncResult?.let { summary ->
                item { SyncResultCard(summary = summary, onDismiss = viewModel::dismissSyncResult) }
            }

            item {
                Button(
                    onClick = { showReceiveQr = true },
                    modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp),
                    enabled  = state.walletAddress.isNotBlank()
                ) {
                    Icon(Icons.Default.QrCode, contentDescription = null)
                    Spacer(Modifier.width(8.dp))
                    Text("Show My Wallet QR")
                }
            }

            item { PhoneCard(state.phone) }

            item { WalletAddressCard(state.walletAddress) }

            if (state.effectivePendingLcu > 0) {
                item { PendingBanner(pending = state.effectivePendingLcu) { viewModel.sync() } }
            }

            if (!state.offlineModeEnabled) {
                item { CompromisedBanner() }
            }

            item {
                Text(
                    "Recent Transactions",
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.Bold,
                    modifier = Modifier.padding(horizontal = 16.dp)
                )
            }

            if (state.history.isEmpty()) {
                item {
                    Text(
                        "No transactions yet",
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(32.dp)
                            .wrapContentWidth(Alignment.CenterHorizontally)
                    )
                }
            }

            items(state.history) { record ->
                TransactionRow(record = record, currentWallet = state.walletAddress)
            }
        }

        if (showReceiveQr) {
            ReceiveQrDialog(
                payload = viewModel.receiveQrPayload(),
                phone   = state.phone,
                onDismiss = { showReceiveQr = false }
            )
        }
    }
}

@Composable
fun ReceiveQrDialog(payload: String, phone: String, onDismiss: () -> Unit) {
    val qr = remember(payload) { QRGenerator.generate(payload, 800) }
    AlertDialog(
        onDismissRequest = onDismiss,
        confirmButton = { TextButton(onClick = onDismiss) { Text("Done") } },
        title = { Text("Receive Payment") },
        text = {
            Column(horizontalAlignment = Alignment.CenterHorizontally) {
                Text(
                    "Have the sender scan this QR. They'll type the amount and send.",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant
                )
                Spacer(Modifier.height(12.dp))
                qr?.let {
                    Image(
                        bitmap = it.asImageBitmap(),
                        contentDescription = "Receive QR",
                        modifier = Modifier.size(280.dp)
                    )
                }
                Spacer(Modifier.height(12.dp))
                if (phone.isNotBlank()) {
                    Text(phone, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
                }
            }
        }
    )
}

@Composable
fun BalanceCard(mainLcu: Double) {
    Card(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp),
        colors = CardDefaults.cardColors(containerColor = Color.Transparent)
    ) {
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .background(
                    brush = Brush.linearGradient(listOf(Color(0xFF1565C0), Color(0xFF7B1FA2)))
                )
                .padding(32.dp),
            contentAlignment = Alignment.Center
        ) {
            Column(horizontalAlignment = Alignment.CenterHorizontally) {
                Text("Available Balance", color = Color.White.copy(alpha = 0.8f), fontSize = 14.sp)
                Spacer(Modifier.height(8.dp))
                Text(
                    "%.2f LCU".format(mainLcu),
                    color = Color.White,
                    fontSize = 40.sp,
                    fontWeight = FontWeight.Bold
                )
            }
        }
    }
}

@Composable
fun UnsyncedBanner(
    count: Int,
    outLcu: Double,
    inLcu: Double,
    syncing: Boolean,
    onSync: () -> Unit,
) {
    Card(
        modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.tertiaryContainer)
    ) {
        Row(Modifier.padding(16.dp), verticalAlignment = Alignment.CenterVertically) {
            Icon(Icons.Default.CloudOff, contentDescription = null,
                 tint = MaterialTheme.colorScheme.tertiary)
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f)) {
                Text("$count offline payment${if (count == 1) "" else "s"} pending sync",
                     fontWeight = FontWeight.Bold)
                val pieces = buildList {
                    if (outLcu > 0) add("Sent %.2f".format(outLcu))
                    if (inLcu  > 0) add("Received %.2f".format(inLcu))
                }
                if (pieces.isNotEmpty()) {
                    Text(pieces.joinToString("  ·  "),
                         style = MaterialTheme.typography.bodySmall,
                         color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            Spacer(Modifier.width(8.dp))
            Button(onClick = onSync, enabled = !syncing) {
                if (syncing) CircularProgressIndicator(Modifier.size(20.dp))
                else Text("Sync Now")
            }
        }
    }
}

@Composable
fun SyncResultCard(summary: com.paylix.data.local.SyncSummary, onDismiss: () -> Unit) {
    val bg = if (summary.rejected > 0) MaterialTheme.colorScheme.errorContainer
             else MaterialTheme.colorScheme.primaryContainer
    Card(
        modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp),
        colors = CardDefaults.cardColors(containerColor = bg),
    ) {
        Row(Modifier.padding(16.dp), verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text("Sync complete", fontWeight = FontWeight.Bold)
                val pieces = buildList {
                    if (summary.settled > 0)       add("${summary.settled} settled")
                    if (summary.alreadySynced > 0) add("${summary.alreadySynced} already synced")
                    if (summary.rejected > 0)      add("${summary.rejected} rejected")
                }
                Text(pieces.joinToString(" · "), style = MaterialTheme.typography.bodySmall)
                summary.errors.forEach {
                    Text(it, style = MaterialTheme.typography.bodySmall,
                         color = MaterialTheme.colorScheme.error)
                }
            }
            IconButton(onClick = onDismiss) {
                Icon(Icons.Default.Close, contentDescription = "Dismiss")
            }
        }
    }
}

@Composable
fun PhoneCard(phone: String) {
    val clipboard = LocalClipboardManager.current

    Card(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp)
    ) {
        Row(
            modifier = Modifier.padding(16.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            Column(Modifier.weight(1f)) {
                Text(
                    "Receive Payments At",
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant
                )
                Spacer(Modifier.height(4.dp))
                Text(
                    phone.ifBlank { "—" },
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.Bold
                )
                Text(
                    "Share this number with senders",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant
                )
            }
            Spacer(Modifier.width(8.dp))
            IconButton(
                onClick = {
                    if (phone.isNotBlank()) clipboard.setText(AnnotatedString(phone))
                },
                enabled = phone.isNotBlank()
            ) {
                Icon(Icons.Default.ContentCopy, contentDescription = "Copy phone")
            }
        }
    }
}

/**
 * Formats a 0x… address as "0x70…79C8" — full address still goes to clipboard.
 */
private fun shortAddr(addr: String): String =
    if (addr.length >= 10) "${addr.take(6)}…${addr.takeLast(4)}" else addr

@Composable
fun WalletAddressCard(address: String) {
    val clipboard = LocalClipboardManager.current

    Card(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp)
    ) {
        Row(
            modifier = Modifier.padding(16.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            Column(Modifier.weight(1f)) {
                Text(
                    "Wallet Address",
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant
                )
                Spacer(Modifier.height(4.dp))
                Text(
                    if (address.isBlank()) "—" else shortAddr(address),
                    style = MaterialTheme.typography.bodyMedium.copy(fontFamily = FontFamily.Monospace)
                )
            }
            Spacer(Modifier.width(8.dp))
            IconButton(
                onClick = {
                    if (address.isNotBlank()) clipboard.setText(AnnotatedString(address))
                },
                enabled = address.isNotBlank()
            ) {
                Icon(Icons.Default.ContentCopy, contentDescription = "Copy address")
            }
        }
    }
}

@Composable
fun PendingBanner(pending: Double, onSync: () -> Unit) {
    Card(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 16.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.tertiaryContainer)
    ) {
        Row(
            modifier = Modifier.padding(16.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            Icon(Icons.Default.Schedule, contentDescription = null, tint = MaterialTheme.colorScheme.tertiary)
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f)) {
                Text("Pending: %.2f LCU".format(pending), fontWeight = FontWeight.Bold)
                Text("Sync to unlock funds", style = MaterialTheme.typography.bodySmall)
            }
            Button(onClick = onSync) { Text("Sync") }
        }
    }
}

@Composable
fun CompromisedBanner() {
    Card(
        modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp),
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.errorContainer)
    ) {
        Row(Modifier.padding(16.dp), verticalAlignment = Alignment.CenterVertically) {
            Icon(Icons.Default.Shield, contentDescription = null, tint = MaterialTheme.colorScheme.error)
            Spacer(Modifier.width(12.dp))
            Text(
                "Offline mode disabled — device integrity failed",
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onErrorContainer
            )
        }
    }
}

@Composable
fun TransactionRow(record: TransactionRecord, currentWallet: String) {
    val isSender = record.counterparty != currentWallet
    val amountText = (if (isSender) "-" else "+") + "%.2f LCU".format(record.amount / 100.0)
    val color = if (isSender) MaterialTheme.colorScheme.error else Color(0xFF2E7D32)
    val icon = if (isSender) Icons.Default.ArrowUpward else Icons.Default.ArrowDownward

    ListItem(
        headlineContent = {
            Text(record.type.replace("_", " ").replaceFirstChar { it.uppercase() })
        },
        supportingContent = {
            Text(record.counterparty.take(14) + "...", style = MaterialTheme.typography.bodySmall)
        },
        leadingContent = {
            Icon(icon, contentDescription = null, tint = color)
        },
        trailingContent = {
            Column(horizontalAlignment = Alignment.End) {
                Text(amountText, color = color, fontWeight = FontWeight.Bold)
                Text(
                    record.status.replaceFirstChar { it.uppercase() },
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant
                )
            }
        }
    )
    HorizontalDivider(modifier = Modifier.padding(horizontal = 16.dp))
}

// Missing import for gradient background
private fun Modifier.background(brush: androidx.compose.ui.graphics.Brush) =
    this.then(Modifier.drawBehind { drawRect(brush) })
