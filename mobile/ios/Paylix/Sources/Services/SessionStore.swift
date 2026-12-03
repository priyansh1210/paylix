import Foundation
import Combine

@MainActor
final class SessionStore: ObservableObject {
    @Published var isAuthenticated = false
    @Published var walletAddress: String = ""
    @Published var balance: WalletBalance = WalletBalance(mainLCU: 0, pendingLCU: 0)
    @Published var isOfflineModeEnabled = true
    @Published var error: String?

    private let api = APIClient.shared
    private let enclave = SecureEnclaveService.shared

    // ── Init ──────────────────────────────────────────────────────────────────

    init() {
        if KeychainHelper.shared.read(key: "paylix.jwt") != nil {
            isAuthenticated = true
            walletAddress = KeychainHelper.shared.read(key: "paylix.wallet") ?? ""
            Task { await refreshBalance() }
        }
    }

    // ── Registration ──────────────────────────────────────────────────────────

    func register(password: String) async {
        do {
            // Generate hardware-bound key and derive wallet address
            try enclave.generateKey()
            let addr = try enclave.walletAddress()
            let deviceID = UIDevice.current.identifierForVendor?.uuidString ?? UUID().uuidString

            _ = try await api.register(
                wallet: addr,
                deviceID: deviceID,
                password: password,
                platform: "ios"
            )

            let token = try await api.login(wallet: addr, password: password, deviceID: deviceID)
            KeychainHelper.shared.save(key: "paylix.jwt",    value: token)
            KeychainHelper.shared.save(key: "paylix.wallet", value: addr)

            walletAddress = addr
            isAuthenticated = true

            // Attest device integrity (App Attest / DeviceCheck)
            await attestDevice()
            await refreshBalance()

        } catch {
            self.error = error.localizedDescription
        }
    }

    // ── Login ─────────────────────────────────────────────────────────────────

    func login(wallet: String, password: String) async {
        do {
            let deviceID = UIDevice.current.identifierForVendor?.uuidString ?? UUID().uuidString
            let token = try await api.login(wallet: wallet, password: password, deviceID: deviceID)
            KeychainHelper.shared.save(key: "paylix.jwt",    value: token)
            KeychainHelper.shared.save(key: "paylix.wallet", value: wallet)
            walletAddress = wallet
            isAuthenticated = true
            await refreshBalance()
        } catch {
            self.error = error.localizedDescription
        }
    }

    // ── Logout ────────────────────────────────────────────────────────────────

    func logout() async {
        try? await api.logout()
        KeychainHelper.shared.delete(key: "paylix.jwt")
        KeychainHelper.shared.delete(key: "paylix.wallet")
        isAuthenticated = false
    }

    // ── Balance ───────────────────────────────────────────────────────────────

    func refreshBalance() async {
        do {
            balance = try await api.getBalance()
        } catch {
            self.error = error.localizedDescription
        }
    }

    // ── Device attestation ────────────────────────────────────────────────────

    private func attestDevice() async {
        // In production: use Apple's App Attest (DCAppAttestService).
        // For MVP, we send a basic attestation flag.
        do {
            try await api.attestDevice(ok: true)
            isOfflineModeEnabled = true
        } catch {
            isOfflineModeEnabled = false
            self.error = "Device integrity check failed. Offline mode disabled."
        }
    }
}
