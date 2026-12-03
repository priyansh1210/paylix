package com.paylix.ui.payment

import android.Manifest
import android.content.pm.PackageManager
import android.graphics.Bitmap
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.camera.core.CameraSelector
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.Preview
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CameraAlt
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.QrCodeScanner
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalLifecycleOwner
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import androidx.hilt.navigation.compose.hiltViewModel
import com.google.mlkit.vision.barcode.BarcodeScanning
import com.google.mlkit.vision.barcode.common.Barcode
import com.google.mlkit.vision.common.InputImage
import com.paylix.util.QRGenerator
import java.util.concurrent.Executors

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SendPaymentScreen(viewModel: OfflineSendViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsState()

    Scaffold(topBar = { TopAppBar(title = { Text("Send Payment") }) }) { padding ->
        Box(Modifier.padding(padding).fillMaxSize()) {
            when (val step = state.step) {
                is OfflineSendStep.ChooseReceiver ->
                    ScanReceiverStep(onScanned = viewModel::onReceiverScanned)

                is OfflineSendStep.EnterAmount ->
                    EnterAmountStep(
                        receiver        = step.receiver,
                        availableBase   = state.availableBase,
                        offlineSlotsLeft = state.offlineSlotsLeft,
                        onPay           = viewModel::pay,
                        onCancel        = viewModel::reset,
                    )

                is OfflineSendStep.Signed ->
                    OfflinePaymentQrStep(
                        payload  = step.payloadJson,
                        amount   = step.amount,
                        receiver = step.receiver,
                        onDone   = viewModel::reset,
                    )

                is OfflineSendStep.Error -> ErrorBanner(message = step.message, onRetry = viewModel::reset)
            }
        }
    }
}

// ── Step 1: scan receiver's "My Wallet" QR ───────────────────────────────────

@Composable
private fun ScanReceiverStep(onScanned: (String) -> Unit) {
    val context = LocalContext.current
    var hasPerm by remember {
        mutableStateOf(
            ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA)
                == PackageManager.PERMISSION_GRANTED
        )
    }
    val launcher = rememberLauncherForActivityResult(
        ActivityResultContracts.RequestPermission()
    ) { hasPerm = it }

    LaunchedEffect(Unit) { if (!hasPerm) launcher.launch(Manifest.permission.CAMERA) }

    if (!hasPerm) {
        Column(
            modifier = Modifier.fillMaxSize().padding(32.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.Center,
        ) {
            Icon(Icons.Default.CameraAlt, contentDescription = null, modifier = Modifier.size(64.dp),
                 tint = MaterialTheme.colorScheme.primary)
            Spacer(Modifier.height(16.dp))
            Text("Camera permission required", style = MaterialTheme.typography.titleMedium)
            Spacer(Modifier.height(8.dp))
            Text("To pay, scan the receiver's My Wallet QR.", textAlign = TextAlign.Center,
                 color = MaterialTheme.colorScheme.onSurfaceVariant)
            Spacer(Modifier.height(24.dp))
            Button(onClick = { launcher.launch(Manifest.permission.CAMERA) },
                   modifier = Modifier.fillMaxWidth()) { Text("Grant Camera Access") }
        }
        return
    }

    val lifecycleOwner = LocalLifecycleOwner.current
    val executor = remember { Executors.newSingleThreadExecutor() }
    var scanned by remember { mutableStateOf(false) }

    Box(modifier = Modifier.fillMaxSize()) {
        AndroidView(
            factory = { ctx ->
                val previewView = PreviewView(ctx)
                val cameraProviderFuture = ProcessCameraProvider.getInstance(ctx)
                cameraProviderFuture.addListener({
                    val cameraProvider = cameraProviderFuture.get()
                    val preview = Preview.Builder().build().apply {
                        setSurfaceProvider(previewView.surfaceProvider)
                    }
                    val barcodeScanner = BarcodeScanning.getClient()
                    val imageAnalysis = ImageAnalysis.Builder().build().apply {
                        setAnalyzer(executor) { imageProxy ->
                            if (!scanned) {
                                val image = InputImage.fromMediaImage(
                                    imageProxy.image!!, imageProxy.imageInfo.rotationDegrees
                                )
                                barcodeScanner.process(image)
                                    .addOnSuccessListener { barcodes ->
                                        barcodes.firstOrNull { it.format == Barcode.FORMAT_QR_CODE }
                                            ?.rawValue?.let { value ->
                                                scanned = true
                                                onScanned(value)
                                            }
                                    }
                                    .addOnCompleteListener { imageProxy.close() }
                            } else {
                                imageProxy.close()
                            }
                        }
                    }
                    cameraProvider.bindToLifecycle(
                        lifecycleOwner,
                        CameraSelector.DEFAULT_BACK_CAMERA,
                        preview,
                        imageAnalysis
                    )
                }, ctx.mainExecutor)
                previewView
            },
            modifier = Modifier.fillMaxSize()
        )
        Surface(
            color = MaterialTheme.colorScheme.surface.copy(alpha = 0.85f),
            shape = MaterialTheme.shapes.medium,
            modifier = Modifier.align(Alignment.BottomCenter).padding(bottom = 32.dp),
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 10.dp),
            ) {
                Icon(Icons.Default.QrCodeScanner, contentDescription = null)
                Spacer(Modifier.width(8.dp))
                Text("Scan the receiver's My Wallet QR")
            }
        }
    }
}

// ── Step 2: type amount + send ───────────────────────────────────────────────

@Composable
private fun EnterAmountStep(
    receiver: ReceiverInfo,
    availableBase: Long,
    offlineSlotsLeft: Int,
    onPay: (Double) -> Unit,
    onCancel: () -> Unit,
) {
    var amountText by remember { mutableStateOf("") }
    val amount = amountText.toDoubleOrNull() ?: 0.0

    Column(
        modifier = Modifier.padding(16.dp).fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(16.dp)
    ) {
        Card {
            Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text("Paying", style = MaterialTheme.typography.labelMedium,
                     color = MaterialTheme.colorScheme.onSurfaceVariant)
                if (receiver.phone.isNotBlank()) {
                    Text(receiver.phone, style = MaterialTheme.typography.titleMedium,
                         fontWeight = FontWeight.Bold)
                }
                Text(shortAddr(receiver.wallet), style = MaterialTheme.typography.bodySmall,
                     color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }

        OutlinedTextField(
            value = amountText,
            onValueChange = { amountText = it },
            label = { Text("Amount (LCU)") },
            supportingText = {
                Text("Available offline: ${"%.2f".format(availableBase / 100.0)} LCU · " +
                     "Slots left this sync: $offlineSlotsLeft · Max 500 LCU per pay")
            },
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
            singleLine = true,
            modifier = Modifier.fillMaxWidth(),
        )

        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            OutlinedButton(onClick = onCancel, modifier = Modifier.weight(1f)) { Text("Cancel") }
            Button(
                onClick = { onPay(amount) },
                enabled = amount > 0 && offlineSlotsLeft > 0,
                modifier = Modifier.weight(1f),
            ) { Text("Generate Payment QR") }
        }
    }
}

// ── Step 3: show signed offline payment QR ───────────────────────────────────

@Composable
private fun OfflinePaymentQrStep(
    payload: String,
    amount: Long,
    receiver: ReceiverInfo,
    onDone: () -> Unit,
) {
    val qr: Bitmap? = remember(payload) { QRGenerator.generate(payload, 800) }
    Column(
        modifier = Modifier.fillMaxSize().padding(24.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text("Show this QR to receiver", style = MaterialTheme.typography.titleMedium)
        qr?.let {
            Image(bitmap = it.asImageBitmap(), contentDescription = "Payment QR",
                  modifier = Modifier.size(280.dp))
        }
        Card(modifier = Modifier.fillMaxWidth()) {
            Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                    Text("Amount", color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Text("%.2f LCU".format(amount / 100.0), fontWeight = FontWeight.Bold)
                }
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
                    Text("To",     color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Text(if (receiver.phone.isNotBlank()) receiver.phone else shortAddr(receiver.wallet),
                         fontWeight = FontWeight.Bold)
                }
            }
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            Icon(Icons.Default.CheckCircle, contentDescription = null,
                 tint = MaterialTheme.colorScheme.primary)
            Spacer(Modifier.width(8.dp))
            Text("Signed offline on this device · valid 60 s",
                 style = MaterialTheme.typography.bodySmall)
        }
        Text(
            "Funds were deducted locally. They'll settle on the server next time either of you syncs.",
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            textAlign = TextAlign.Center,
        )
        Button(onClick = onDone, modifier = Modifier.fillMaxWidth()) { Text("Done") }
    }
}

@Composable
private fun ErrorBanner(message: String, onRetry: () -> Unit) {
    Column(
        modifier = Modifier.fillMaxSize().padding(32.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Card(
            colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.errorContainer)
        ) {
            Text(message, modifier = Modifier.padding(16.dp),
                 color = MaterialTheme.colorScheme.onErrorContainer,
                 textAlign = TextAlign.Center)
        }
        Spacer(Modifier.height(16.dp))
        Button(onClick = onRetry, modifier = Modifier.fillMaxWidth().height(50.dp)) { Text("Try Again") }
    }
}

private fun shortAddr(addr: String): String =
    if (addr.length >= 10) "${addr.take(6)}…${addr.takeLast(4)}" else addr

// Shared by ReceivePaymentScreen — left here so the receive flow keeps working
// while it's still on the legacy online API. Will move once Phase 3 rebuilds
// the receive screen around local verification.
@Composable
fun InfoRow(label: String, value: String) {
    Row(modifier = Modifier.fillMaxWidth()) {
        Text(label, color = MaterialTheme.colorScheme.onSurfaceVariant,
             modifier = Modifier.width(80.dp))
        Text(value, fontWeight = FontWeight.Bold,
             style = MaterialTheme.typography.bodyMedium)
    }
}
