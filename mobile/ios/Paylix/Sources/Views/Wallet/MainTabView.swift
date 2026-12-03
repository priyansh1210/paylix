import SwiftUI

struct MainTabView: View {
    var body: some View {
        TabView {
            WalletView()
                .tabItem { Label("Wallet", systemImage: "wallet.pass.fill") }

            SendPaymentView()
                .tabItem { Label("Send", systemImage: "arrow.up.circle.fill") }

            ReceivePaymentView()
                .tabItem { Label("Receive", systemImage: "arrow.down.circle.fill") }
        }
    }
}
