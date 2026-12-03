import Foundation

/// Mirrors the backend Voucher JSON payload — also the QR-encoded packet.
struct Voucher: Codable, Identifiable {
    let id: String
    let sender: String       // wallet address
    let receiver: String     // wallet address
    let amount: UInt64       // LCU base units (2 decimals)
    let nonce: UInt64
    let expiry: TimeInterval // Unix timestamp
    let signature: String    // hex-encoded ECDSA sig from backend

    // QR compact payload keys
    enum CodingKeys: String, CodingKey {
        case id
        case sender   = "s"
        case receiver = "r"
        case amount   = "a"
        case nonce    = "n"
        case expiry   = "e"
        case signature = "sig"
    }

    /// Human-readable LCU amount (divide base units by 100)
    var displayAmount: String {
        let lcu = Double(amount) / 100.0
        return String(format: "%.2f LCU", lcu)
    }

    var isExpired: Bool {
        Date().timeIntervalSince1970 > expiry
    }
}

struct WalletBalance: Codable {
    let mainLCU:    Double
    let pendingLCU: Double

    enum CodingKeys: String, CodingKey {
        case mainLCU    = "main_lcu"
        case pendingLCU = "pending_lcu"
    }
}

struct TransactionRecord: Codable, Identifiable {
    let id:           String
    let type:         String
    let amount:       UInt64
    let counterparty: String
    let txHash:       String
    let status:       String
    let createdAt:    String

    enum CodingKeys: String, CodingKey {
        case id, type, amount, counterparty, status
        case txHash    = "tx_hash"
        case createdAt = "created_at"
    }
}
