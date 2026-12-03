import SwiftUI

struct WalletView: View {
    @EnvironmentObject var session: SessionStore
    @State private var history: [TransactionRecord] = []
    @State private var isLoading = false

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 20) {
                    // Balance card
                    BalanceCard(balance: session.balance)

                    // Offline mode banner
                    if !session.isOfflineModeEnabled {
                        HStack {
                            Image(systemName: "exclamationmark.shield.fill")
                            Text("Offline mode disabled — device integrity failed")
                                .font(.caption)
                        }
                        .foregroundStyle(.white)
                        .padding()
                        .background(Color.red)
                        .clipShape(RoundedRectangle(cornerRadius: 10))
                        .padding(.horizontal)
                    }

                    // Pending balance info
                    if session.balance.pendingLCU > 0 {
                        HStack {
                            Image(systemName: "clock.fill")
                                .foregroundStyle(.orange)
                            VStack(alignment: .leading) {
                                Text("Pending: \(String(format: "%.2f LCU", session.balance.pendingLCU))")
                                    .font(.subheadline.bold())
                                Text("Sync to unlock funds")
                                    .font(.caption)
                                    .foregroundStyle(.secondary)
                            }
                            Spacer()
                            Button("Sync Now") {
                                Task { await sync() }
                            }
                            .buttonStyle(.borderedProminent)
                            .tint(.orange)
                        }
                        .padding()
                        .background(Color.orange.opacity(0.1))
                        .clipShape(RoundedRectangle(cornerRadius: 12))
                        .padding(.horizontal)
                    }

                    // Transaction history
                    VStack(alignment: .leading, spacing: 12) {
                        Text("Recent Transactions")
                            .font(.headline)
                            .padding(.horizontal)

                        if history.isEmpty && !isLoading {
                            Text("No transactions yet")
                                .foregroundStyle(.secondary)
                                .frame(maxWidth: .infinity)
                                .padding()
                        }

                        ForEach(history) { record in
                            TransactionRow(record: record, currentWallet: session.walletAddress)
                        }
                    }
                }
                .padding(.vertical)
            }
            .navigationTitle("Wallet")
            .toolbar {
                ToolbarItem(placement: .navigationBarTrailing) {
                    Button {
                        Task {
                            await session.refreshBalance()
                            await loadHistory()
                        }
                    } label: {
                        Image(systemName: "arrow.clockwise")
                    }
                }
            }
            .task {
                await loadHistory()
            }
        }
    }

    private func loadHistory() async {
        isLoading = true
        history = (try? await APIClient.shared.getHistory()) ?? []
        isLoading = false
    }

    private func sync() async {
        try? await APIClient.shared.sync()
        await session.refreshBalance()
    }
}

struct BalanceCard: View {
    let balance: WalletBalance

    var body: some View {
        VStack(spacing: 8) {
            Text("Available Balance")
                .font(.subheadline)
                .foregroundStyle(.white.opacity(0.8))
            Text(String(format: "%.2f LCU", balance.mainLCU))
                .font(.system(size: 44, weight: .bold))
                .foregroundStyle(.white)
        }
        .frame(maxWidth: .infinity)
        .padding(32)
        .background(
            LinearGradient(colors: [.blue, .purple], startPoint: .topLeading, endPoint: .bottomTrailing)
        )
        .clipShape(RoundedRectangle(cornerRadius: 20))
        .padding(.horizontal)
    }
}

struct TransactionRow: View {
    let record: TransactionRecord
    let currentWallet: String

    var isSender: Bool { record.counterparty != currentWallet }

    var body: some View {
        HStack {
            Image(systemName: isSender ? "arrow.up.circle.fill" : "arrow.down.circle.fill")
                .font(.title2)
                .foregroundStyle(isSender ? .red : .green)

            VStack(alignment: .leading) {
                Text(record.type.replacingOccurrences(of: "_", with: " ").capitalized)
                    .font(.subheadline.bold())
                Text(record.counterparty.prefix(10) + "...")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }

            Spacer()

            VStack(alignment: .trailing) {
                Text((isSender ? "-" : "+") + String(format: "%.2f LCU", Double(record.amount) / 100))
                    .font(.subheadline.bold())
                    .foregroundStyle(isSender ? .red : .green)
                Text(record.status.capitalized)
                    .font(.caption2)
                    .foregroundStyle(.secondary)
            }
        }
        .padding(.horizontal)
        .padding(.vertical, 8)
    }
}
