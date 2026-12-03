package com.paylix.ui.auth

import android.os.Build
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.paylix.data.api.PaylixApi
import com.paylix.data.db.TokenStore
import com.paylix.data.model.LoginRequest
import com.paylix.data.model.RegisterRequest
import com.paylix.data.model.SendOtpRequest
import com.paylix.security.KeystoreManager
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch
import javax.inject.Inject

// ── Steps ─────────────────────────────────────────────────────────────────────

enum class AuthMode { LOGIN, REGISTER }

sealed class AuthStep {
    /** Choose login or register + enter phone (+ name if registering) */
    data class PhoneEntry(val mode: AuthMode) : AuthStep()
    /** Enter the 6-digit OTP */
    data class OtpEntry(val mode: AuthMode, val phone: String, val name: String) : AuthStep()
    /** Enter email to complete registration (register flow only) */
    data class EmailEntry(val phone: String, val name: String, val otp: String) : AuthStep()
    object Loading : AuthStep()
    object Success : AuthStep()
    data class Error(val prev: AuthStep, val message: String) : AuthStep()
}

// ── ViewModel ─────────────────────────────────────────────────────────────────

@HiltViewModel
class AuthViewModel @Inject constructor(
    private val api:        PaylixApi,
    private val tokenStore: TokenStore,
) : ViewModel() {

    private val _step = MutableStateFlow<AuthStep>(AuthStep.PhoneEntry(AuthMode.LOGIN))
    val step: StateFlow<AuthStep> = _step

    // ── Navigation ────────────────────────────────────────────────────────────

    fun switchMode(mode: AuthMode) {
        _step.value = AuthStep.PhoneEntry(mode)
    }

    fun clearError() {
        val s = _step.value
        if (s is AuthStep.Error) _step.value = s.prev
    }

    // ── Step 1: send OTP ──────────────────────────────────────────────────────

    /** Called when the user taps "Send OTP" on the phone/name screen. */
    fun sendOtp(phone: String, name: String, mode: AuthMode) {
        val prev = _step.value
        viewModelScope.launch {
            _step.value = AuthStep.Loading
            try {
                api.sendOtp(SendOtpRequest(phone))
                _step.value = AuthStep.OtpEntry(mode, phone, name)
            } catch (e: Exception) {
                _step.value = AuthStep.Error(prev, e.message ?: "Failed to send OTP")
            }
        }
    }

    // ── Step 2: verify OTP ────────────────────────────────────────────────────

    /** Called when the user submits the OTP. Behaviour differs by mode. */
    fun verifyOtp(otp: String, mode: AuthMode, phone: String, name: String) {
        val prev = _step.value
        when (mode) {
            AuthMode.LOGIN    -> doLogin(phone, otp, prev)
            AuthMode.REGISTER -> _step.value = AuthStep.EmailEntry(phone, name, otp)
        }
    }

    // ── Step 3 (register only): submit email + register ───────────────────────

    /** Called when the user taps "Create Account" after entering their email. */
    fun register(name: String, phone: String, otp: String, email: String) {
        val prev = _step.value
        viewModelScope.launch {
            _step.value = AuthStep.Loading
            try {
                // Auto-generate wallet address from device keystore
                val walletAddress = ensureWallet()

                val deviceId = Build.ID
                val pubKey = KeystoreManager.publicKeyHex()
                    ?: throw IllegalStateException("Could not read device public key")
                // The register endpoint now mints and returns a JWT, so we don't
                // need a follow-up /auth/login call (which would fail — the OTP
                // is single-use and the register call already consumed it).
                val resp = api.register(
                    RegisterRequest(
                        name          = name,
                        phone         = phone,
                        email         = email,
                        walletAddress = walletAddress,
                        pubKey        = pubKey,
                        deviceId      = deviceId,
                        otp           = otp,
                    )
                )
                tokenStore.saveToken(resp.token)
                tokenStore.saveWallet(walletAddress)
                tokenStore.saveName(name)
                tokenStore.savePhone(phone)
                _step.value = AuthStep.Success
            } catch (e: Exception) {
                _step.value = AuthStep.Error(prev, e.message ?: "Registration failed")
            }
        }
    }

    // ── Private helpers ───────────────────────────────────────────────────────

    private fun doLogin(phone: String, otp: String, prev: AuthStep) {
        viewModelScope.launch {
            _step.value = AuthStep.Loading
            try {
                val deviceId = Build.ID
                val authResp = api.login(LoginRequest(phone, otp, deviceId))
                tokenStore.saveToken(authResp.token)
                tokenStore.savePhone(phone)
                // Re-derive the wallet from the Keystore (it survives logout) so
                // the Wallet screen has an address to display.
                KeystoreManager.walletAddress()?.let { tokenStore.saveWallet(it) }
                _step.value = AuthStep.Success
            } catch (e: Exception) {
                _step.value = AuthStep.Error(prev, e.message ?: "Login failed")
            }
        }
    }

    /** Returns the existing wallet address, or generates a new key pair if needed. */
    private fun ensureWallet(): String {
        if (!KeystoreManager.hasKey()) {
            KeystoreManager.generateKeyPair()
        }
        return KeystoreManager.walletAddress()
            ?: throw IllegalStateException("Could not derive wallet address from keystore")
    }
}
