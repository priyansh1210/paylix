import SwiftUI

struct AuthView: View {
    @EnvironmentObject var session: SessionStore
    @State private var mode: AuthMode = .login
    @State private var wallet = ""
    @State private var password = ""
    @State private var isLoading = false

    enum AuthMode { case login, register }

    var body: some View {
        NavigationStack {
            VStack(spacing: 24) {
                // Logo
                VStack(spacing: 8) {
                    Image(systemName: "bitcoinsign.circle.fill")
                        .font(.system(size: 64))
                        .foregroundStyle(.blue)
                    Text("Paylix")
                        .font(.largeTitle.bold())
                    Text("Secure Offline Payments")
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                }
                .padding(.top, 48)

                // Mode toggle
                Picker("Mode", selection: $mode) {
                    Text("Sign In").tag(AuthMode.login)
                    Text("Create Wallet").tag(AuthMode.register)
                }
                .pickerStyle(.segmented)
                .padding(.horizontal)

                // Form
                VStack(spacing: 16) {
                    if mode == .login {
                        TextField("Wallet Address (0x...)", text: $wallet)
                            .textFieldStyle(.roundedBorder)
                            .autocapitalization(.none)
                            .keyboardType(.asciiCapable)
                    }

                    SecureField("Password", text: $password)
                        .textFieldStyle(.roundedBorder)
                }
                .padding(.horizontal)

                // Error
                if let error = session.error {
                    Text(error)
                        .foregroundStyle(.red)
                        .font(.caption)
                        .multilineTextAlignment(.center)
                        .padding(.horizontal)
                }

                // Action button
                Button {
                    Task { await submit() }
                } label: {
                    if isLoading {
                        ProgressView().tint(.white)
                    } else {
                        Text(mode == .login ? "Sign In" : "Create Wallet")
                            .bold()
                    }
                }
                .frame(maxWidth: .infinity)
                .padding()
                .background(Color.blue)
                .foregroundStyle(.white)
                .clipShape(RoundedRectangle(cornerRadius: 12))
                .padding(.horizontal)
                .disabled(isLoading || password.count < 8)

                if mode == .register {
                    Text("A hardware-bound wallet key will be generated\nin your device's Secure Enclave.")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                }

                Spacer()
            }
        }
    }

    private func submit() async {
        isLoading = true
        defer { isLoading = false }

        if mode == .register {
            await session.register(password: password)
        } else {
            await session.login(wallet: wallet, password: password)
        }
    }
}
