import SwiftUI

/// Sender flow: enter amount → backend issues voucher → display QR for receiver to scan.
struct SendPaymentView: View {
    @EnvironmentObject var session: SessionStore
    @State private var receiverWallet = ""
    @State private var amountText = ""
    @State private var voucher: Voucher?
    @State private var qrImage: UIImage?
    @State private var isLoading = false
    @State private var error: String?

    var body: some View {
        NavigationStack {
            if let voucher, let qr = qrImage {
                VoucherQRView(voucher: voucher, qrImage: qr) {
                    self.voucher = nil
                    self.qrImage = nil
                }
            } else {
                Form {
                    Section("Receiver") {
                        TextField("Wallet Address (0x...)", text: $receiverWallet)
                            .autocapitalization(.none)
                    }

                    Section("Amount (LCU)") {
                        TextField("0.00", text: $amountText)
                            .keyboardType(.decimalPad)
                        Text("Available: \(String(format: "%.2f LCU", session.balance.mainLCU))")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }

                    if let error {
                        Section {
                            Text(error).foregroundStyle(.red).font(.caption)
                        }
                    }

                    Section {
                        Button {
                            Task { await issue() }
                        } label: {
                            if isLoading {
                                ProgressView()
                            } else {
                                Label("Generate Payment QR", systemImage: "qrcode")
                                    .frame(maxWidth: .infinity)
                            }
                        }
                        .disabled(isLoading || !isValid)
                    }
                }
                .navigationTitle("Send Payment")
            }
        }
    }

    private var isValid: Bool {
        !receiverWallet.isEmpty && (Double(amountText) ?? 0) > 0
    }

    private func issue() async {
        guard let lcuDouble = Double(amountText) else { return }
        let baseUnits = UInt64(lcuDouble * 100)

        isLoading = true
        error = nil
        defer { isLoading = false }

        do {
            let v = try await APIClient.shared.issueVoucher(receiverWallet: receiverWallet, amount: baseUnits)
            qrImage = QRService.generateQR(from: v.qrPayload ?? v.id, size: 300)
            voucher = v
            await session.refreshBalance()
        } catch {
            self.error = error.localizedDescription
        }
    }
}

/// Shows the generated QR code for the receiver to scan.
struct VoucherQRView: View {
    let voucher: Voucher
    let qrImage: UIImage
    let onDone: () -> Void

    var body: some View {
        VStack(spacing: 24) {
            Text("Show this QR to receiver")
                .font(.headline)

            Image(uiImage: qrImage)
                .interpolation(.none)
                .resizable()
                .scaledToFit()
                .frame(width: 280, height: 280)
                .padding()
                .background(Color.white)
                .clipShape(RoundedRectangle(cornerRadius: 16))
                .shadow(radius: 8)

            VStack(spacing: 8) {
                InfoRow(label: "Amount",   value: voucher.displayAmount)
                InfoRow(label: "Receiver", value: String(voucher.receiver.prefix(18)) + "...")
                InfoRow(label: "Expires",  value: formatExpiry(voucher.expiry))
                InfoRow(label: "Nonce",    value: "#\(voucher.nonce)")
            }
            .padding()
            .background(Color(.systemGray6))
            .clipShape(RoundedRectangle(cornerRadius: 12))
            .padding(.horizontal)

            HStack {
                Image(systemName: "lock.shield.fill").foregroundStyle(.green)
                Text("Signed by Paylix backend · Secure")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }

            Button("Done", action: onDone)
                .buttonStyle(.borderedProminent)
        }
        .padding()
        .navigationTitle("Payment QR")
        .navigationBarTitleDisplayMode(.inline)
    }

    private func formatExpiry(_ ts: TimeInterval) -> String {
        let date = Date(timeIntervalSince1970: ts)
        let formatter = DateFormatter()
        formatter.dateStyle = .short
        formatter.timeStyle = .short
        return formatter.string(from: date)
    }
}

struct InfoRow: View {
    let label: String
    let value: String
    var body: some View {
        HStack {
            Text(label).foregroundStyle(.secondary).frame(width: 70, alignment: .leading)
            Text(value).bold()
            Spacer()
        }
        .font(.subheadline)
    }
}
