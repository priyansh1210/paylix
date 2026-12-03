import Foundation

/// Lightweight async/await HTTP client for the Paylix backend.
final class APIClient {
    static let shared = APIClient()
    private init() {}

    // Development: http://localhost:8080/api/v1  (iOS simulator reaches host as localhost)
    // Production:  https://api.paylix.app/api/v1
    private let baseURL = URL(string: ProcessInfo.processInfo.environment["API_BASE_URL"] ?? "http://localhost:8080/api/v1")!
    private var token: String? {
        KeychainHelper.shared.read(key: "paylix.jwt")
    }

    // ── Auth ──────────────────────────────────────────────────────────────────

    func register(wallet: String, deviceID: String, password: String, platform: String) async throws -> String {
        let body: [String: Any] = [
            "wallet_address": wallet,
            "device_id": deviceID,
            "password": password,
            "platform": platform,
        ]
        let resp: [String: Any] = try await post("/auth/register", body: body)
        return resp["user_id"] as? String ?? ""
    }

    func login(wallet: String, password: String, deviceID: String) async throws -> String {
        let body: [String: Any] = [
            "wallet_address": wallet,
            "device_id": deviceID,
            "password": password,
        ]
        let resp: [String: String] = try await post("/auth/login", body: body)
        guard let t = resp["token"] else { throw APIError.invalidResponse }
        return t
    }

    func logout() async throws {
        let _: [String: String] = try await post("/auth/logout", body: [:])
    }

    // ── Wallet ────────────────────────────────────────────────────────────────

    func getBalance() async throws -> WalletBalance {
        try await get("/wallet/balance")
    }

    func getHistory() async throws -> [TransactionRecord] {
        let resp: [String: [TransactionRecord]] = try await get("/wallet/history")
        return resp["transactions"] ?? []
    }

    func sync() async throws {
        let _: [String: String] = try await post("/wallet/sync", body: [:])
    }

    // ── Vouchers ──────────────────────────────────────────────────────────────

    func issueVoucher(receiverWallet: String, amount: UInt64) async throws -> Voucher {
        let body: [String: Any] = [
            "receiver_wallet": receiverWallet,
            "amount": amount,
        ]
        return try await post("/voucher/issue", body: body)
    }

    func creditPending(voucher: Voucher) async throws {
        let encoder = JSONEncoder()
        let data = try encoder.encode(voucher)
        let body = try JSONSerialization.jsonObject(with: data) as! [String: Any]
        let _: [String: String] = try await post("/voucher/credit-pending", body: body)
    }

    // ── Device attestation ────────────────────────────────────────────────────

    func attestDevice(ok: Bool, reason: String = "") async throws {
        let body: [String: Any] = ["attestation_ok": ok, "reason": reason]
        let _: [String: Any] = try await post("/device/attest", body: body)
    }

    // ── HTTP primitives ───────────────────────────────────────────────────────

    private func get<T: Decodable>(_ path: String) async throws -> T {
        var req = URLRequest(url: baseURL.appendingPathComponent(path))
        req.httpMethod = "GET"
        attachAuth(&req)
        return try await execute(req)
    }

    private func post<T: Decodable>(_ path: String, body: [String: Any]) async throws -> T {
        var req = URLRequest(url: baseURL.appendingPathComponent(path))
        req.httpMethod = "POST"
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        req.httpBody = try JSONSerialization.data(withJSONObject: body)
        attachAuth(&req)
        return try await execute(req)
    }

    private func execute<T: Decodable>(_ req: URLRequest) async throws -> T {
        let (data, response) = try await URLSession.shared.data(for: req)
        guard let http = response as? HTTPURLResponse else { throw APIError.invalidResponse }
        guard (200..<300).contains(http.statusCode) else {
            let msg = (try? JSONSerialization.jsonObject(with: data) as? [String: Any])?["error"] as? String ?? "HTTP \(http.statusCode)"
            throw APIError.serverError(msg)
        }
        return try JSONDecoder().decode(T.self, from: data)
    }

    private func attachAuth(_ req: inout URLRequest) {
        if let t = token {
            req.setValue("Bearer \(t)", forHTTPHeaderField: "Authorization")
        }
    }
}

enum APIError: LocalizedError {
    case invalidResponse
    case serverError(String)

    var errorDescription: String? {
        switch self {
        case .invalidResponse:    return "Invalid server response"
        case .serverError(let m): return m
        }
    }
}
