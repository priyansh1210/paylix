import SwiftUI

/// Receiver flow: scan sender's QR → validate voucher → credit pending balance.
struct ReceivePaymentView: View {
    @EnvironmentObject var session: SessionStore
    @State private var phase: Phase = .scanning
    @State private var scannedVoucher: Voucher?
    @State private var error: String?
    @State private var isLoading = false

    enum Phase { case scanning, confirm, success, error }

    var body: some View {
        NavigationStack {
            switch phase {
            case .scanning:
                ZStack(alignment: .bottom) {
                    QRScannerView { payload in
                        handleScan(payload)
                    }
                    Text("Scan sender's payment QR")
                        .font(.subheadline)
                        .foregroundStyle(.white)
                        .padding()
                        .background(Color.black.opacity(0.6))
                        .clipShape(Capsule())
                        .padding(.bottom, 32)
                }
                .ignoresSafeArea()
                .navigationTitle("Receive Payment")

            case .confirm:
                if let v = scannedVoucher {
                    VoucherConfirmView(voucher: v, isLoading: isLoading) {
                        Task { await acceptVoucher(v) }
                    } onCancel: {
                        phase = .scanning
                    }
                }

            case .success:
                VStack(spacing: 24) {
                    Image(systemName: "checkmark.circle.fill")
                        .font(.system(size: 72))
                        .foregroundStyle(.green)
                    Text("Payment Received!")
                        .font(.title.bold())
                    if let v = scannedVoucher {
                        Text(v.displayAmount + " added to Pending Wallet")
                            .foregroundStyle(.secondary)
                        Text("Sync when online to unlock funds.")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                    Button("Done") { phase = .scanning }
                        .buttonStyle(.borderedProminent)
                }
                .padding()
                .navigationTitle("Success")

            case .error:
                VStack(spacing: 16) {
                    Image(systemName: "xmark.circle.fill")
                        .font(.system(size: 64))
                        .foregroundStyle(.red)
                    Text("Payment Failed")
                        .font(.title2.bold())
                    Text(error ?? "Unknown error")
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                    Button("Try Again") { phase = .scanning }
                        .buttonStyle(.borderedProminent)
                }
                .padding()
            }
        }
    }

    private func handleScan(_ payload: String) {
        do {
            let v = try QRService.parsePayload(payload)
            guard !v.isExpired else {
                error = "This voucher has expired."
                phase = .error
                return
            }
            scannedVoucher = v
            phase = .confirm
        } catch {
            self.error = "Invalid QR code."
            phase = .error
        }
    }

    private func acceptVoucher(_ v: Voucher) async {
        isLoading = true
        defer { isLoading = false }
        do {
            try await APIClient.shared.creditPending(voucher: v)
            await session.refreshBalance()
            phase = .success
        } catch {
            self.error = error.localizedDescription
            phase = .error
        }
    }
}

struct VoucherConfirmView: View {
    let voucher: Voucher
    let isLoading: Bool
    let onAccept: () -> Void
    let onCancel: () -> Void

    var body: some View {
        VStack(spacing: 24) {
            Image(systemName: "qrcode.viewfinder")
                .font(.system(size: 56))
                .foregroundStyle(.blue)

            Text("Incoming Payment")
                .font(.title2.bold())

            VStack(spacing: 12) {
                InfoRow(label: "Amount",  value: voucher.displayAmount)
                InfoRow(label: "From",    value: String(voucher.sender.prefix(18)) + "...")
                InfoRow(label: "Nonce",   value: "#\(voucher.nonce)")
                InfoRow(label: "Expires", value: {
                    let d = Date(timeIntervalSince1970: voucher.expiry)
                    let f = DateFormatter(); f.timeStyle = .short; f.dateStyle = .short
                    return f.string(from: d)
                }())
            }
            .padding()
            .background(Color(.systemGray6))
            .clipShape(RoundedRectangle(cornerRadius: 12))
            .padding(.horizontal)

            HStack {
                Image(systemName: "clock.fill").foregroundStyle(.orange)
                Text("Funds go to Pending Wallet until you sync online.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }

            HStack(spacing: 16) {
                Button("Cancel", action: onCancel)
                    .buttonStyle(.bordered)
                    .tint(.red)

                Button {
                    onAccept()
                } label: {
                    if isLoading {
                        ProgressView().tint(.white)
                    } else {
                        Text("Accept Payment")
                    }
                }
                .buttonStyle(.borderedProminent)
                .disabled(isLoading)
            }
        }
        .padding()
        .navigationTitle("Confirm Payment")
        .navigationBarTitleDisplayMode(.inline)
    }
}
