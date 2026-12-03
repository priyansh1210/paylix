package com.paylix.ui.auth

import androidx.compose.foundation.layout.*
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.hilt.navigation.compose.hiltViewModel

@Composable
fun AuthScreen(
    onSuccess: () -> Unit,
    viewModel: AuthViewModel = hiltViewModel(),
) {
    val step by viewModel.step.collectAsState()

    LaunchedEffect(step) {
        if (step is AuthStep.Success) onSuccess()
    }

    Box(
        modifier = Modifier.fillMaxSize().padding(32.dp),
        contentAlignment = Alignment.Center,
    ) {
        when (val s = step) {
            is AuthStep.PhoneEntry -> PhoneEntryScreen(
                mode         = s.mode,
                onSendOtp    = { phone, name -> viewModel.sendOtp(phone, name, s.mode) },
                onSwitchMode = { viewModel.switchMode(it) },
            )

            is AuthStep.OtpEntry -> OtpEntryScreen(
                mode       = s.mode,
                phone      = s.phone,
                onVerify   = { otp -> viewModel.verifyOtp(otp, s.mode, s.phone, s.name) },
                onBack     = { viewModel.switchMode(s.mode) },
            )

            is AuthStep.EmailEntry -> EmailEntryScreen(
                onRegister = { email -> viewModel.register(s.name, s.phone, s.otp, email) },
                onBack     = { viewModel.switchMode(AuthMode.REGISTER) },
            )

            is AuthStep.Loading -> CircularProgressIndicator()

            is AuthStep.Success -> CircularProgressIndicator() // transitioning

            is AuthStep.Error -> ErrorBanner(
                message  = s.message,
                onDismiss = viewModel::clearError,
            )
        }
    }
}

// ── Step 1: Phone (+ Name for register) ──────────────────────────────────────

@Composable
private fun PhoneEntryScreen(
    mode: AuthMode,
    onSendOtp: (phone: String, name: String) -> Unit,
    onSwitchMode: (AuthMode) -> Unit,
) {
    var phone by remember { mutableStateOf("") }
    var name  by remember { mutableStateOf("") }

    val isRegister = mode == AuthMode.REGISTER
    val canProceed = phone.isNotBlank() && (!isRegister || name.isNotBlank())

    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(16.dp),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Text("Paylix", fontSize = 36.sp, fontWeight = FontWeight.Bold)
        Text(
            text  = if (isRegister) "Create your account" else "Sign in to Paylix",
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )

        Spacer(Modifier.height(8.dp))

        if (isRegister) {
            OutlinedTextField(
                value         = name,
                onValueChange = { name = it },
                label         = { Text("Full Name") },
                singleLine    = true,
                modifier      = Modifier.fillMaxWidth(),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Text),
            )
        }

        OutlinedTextField(
            value         = phone,
            onValueChange = { phone = it },
            label         = { Text("Mobile Number") },
            placeholder   = { Text("+1 234 567 8900") },
            singleLine    = true,
            modifier      = Modifier.fillMaxWidth(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Phone),
        )

        Button(
            onClick  = { onSendOtp(phone.trim(), name.trim()) },
            enabled  = canProceed,
            modifier = Modifier.fillMaxWidth().height(50.dp),
        ) {
            Text("Send OTP")
        }

        TextButton(onClick = {
            onSwitchMode(if (isRegister) AuthMode.LOGIN else AuthMode.REGISTER)
        }) {
            Text(if (isRegister) "Already have an account? Sign In" else "New here? Create Account")
        }
    }
}

// ── Step 2: OTP verification ──────────────────────────────────────────────────

@Composable
private fun OtpEntryScreen(
    mode: AuthMode,
    phone: String,
    onVerify: (otp: String) -> Unit,
    onBack: () -> Unit,
) {
    var otp by remember { mutableStateOf("") }

    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(16.dp),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Text("Enter OTP", fontSize = 28.sp, fontWeight = FontWeight.Bold)
        Text(
            text      = "We sent a 6-digit code to\n$phone",
            textAlign = TextAlign.Center,
            color     = MaterialTheme.colorScheme.onSurfaceVariant,
        )

        Spacer(Modifier.height(8.dp))

        OutlinedTextField(
            value         = otp,
            onValueChange = { if (it.length <= 6) otp = it },
            label         = { Text("6-digit OTP") },
            singleLine    = true,
            modifier      = Modifier.fillMaxWidth(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.NumberPassword),
        )

        Button(
            onClick  = { onVerify(otp.trim()) },
            enabled  = otp.length == 6,
            modifier = Modifier.fillMaxWidth().height(50.dp),
        ) {
            Text(if (mode == AuthMode.LOGIN) "Sign In" else "Verify")
        }

        TextButton(onClick = onBack) { Text("Back") }
    }
}

// ── Step 3: Email (register only) ────────────────────────────────────────────

@Composable
private fun EmailEntryScreen(
    onRegister: (email: String) -> Unit,
    onBack: () -> Unit,
) {
    var email by remember { mutableStateOf("") }

    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(16.dp),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Text("Almost there!", fontSize = 28.sp, fontWeight = FontWeight.Bold)
        Text(
            text  = "Enter your email address.\nYour wallet address will be created automatically.",
            textAlign = TextAlign.Center,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )

        Spacer(Modifier.height(8.dp))

        OutlinedTextField(
            value         = email,
            onValueChange = { email = it },
            label         = { Text("Email Address") },
            singleLine    = true,
            modifier      = Modifier.fillMaxWidth(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email),
        )

        Button(
            onClick  = { onRegister(email.trim()) },
            enabled  = email.contains("@") && email.contains("."),
            modifier = Modifier.fillMaxWidth().height(50.dp),
        ) {
            Text("Create Account")
        }

        TextButton(onClick = onBack) { Text("Back") }
    }
}

// ── Error banner ──────────────────────────────────────────────────────────────

@Composable
private fun ErrorBanner(message: String, onDismiss: () -> Unit) {
    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(16.dp),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Card(
            colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.errorContainer),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Text(
                text     = message,
                color    = MaterialTheme.colorScheme.onErrorContainer,
                textAlign = TextAlign.Center,
                modifier = Modifier.padding(16.dp),
            )
        }
        Button(onClick = onDismiss, modifier = Modifier.fillMaxWidth().height(50.dp)) {
            Text("Try Again")
        }
    }
}
