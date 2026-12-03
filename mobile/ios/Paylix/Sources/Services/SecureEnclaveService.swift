import Foundation
import Security
import CryptoKit

/// Manages wallet keys inside the Secure Enclave.
/// Keys are hardware-bound, non-exportable, and protected by biometrics / passcode.
final class SecureEnclaveService {

    static let shared = SecureEnclaveService()
    private init() {}

    private let keyTag = "com.paylix.wallet.secp256r1".data(using: .utf8)!

    // ── Key lifecycle ─────────────────────────────────────────────────────────

    /// Creates a new P-256 private key inside the Secure Enclave.
    /// Returns the compressed public key (33 bytes) that becomes the on-chain identifier.
    @discardableResult
    func generateKey() throws -> Data {
        // Delete any existing key first
        deleteKey()

        var error: Unmanaged<CFError>?
        guard let accessControl = SecAccessControlCreateWithFlags(
            kCFAllocatorDefault,
            kSecAttrAccessibleWhenUnlockedThisDeviceOnly,
            [.privateKeyUsage, .biometryCurrentSet],
            &error
        ) else {
            throw error!.takeRetainedValue()
        }

        let attributes: [String: Any] = [
            kSecAttrKeyType as String:          kSecAttrKeyTypeECSECPrimeRandom,
            kSecAttrKeySizeInBits as String:    256,
            kSecAttrTokenID as String:          kSecAttrTokenIDSecureEnclave,
            kSecPrivateKeyAttrs as String: [
                kSecAttrIsPermanent as String:      true,
                kSecAttrApplicationTag as String:   keyTag,
                kSecAttrAccessControl as String:    accessControl,
            ] as [String: Any],
        ]

        guard let privateKey = SecKeyCreateRandomKey(attributes as CFDictionary, &error) else {
            throw error!.takeRetainedValue()
        }

        guard let publicKey = SecKeyCopyPublicKey(privateKey),
              let pubData = SecKeyCopyExternalRepresentation(publicKey, &error) as Data? else {
            throw error!.takeRetainedValue()
        }

        return pubData // 65-byte uncompressed ANSI X9.63
    }

    /// Loads the existing Secure Enclave private key reference.
    func loadPrivateKey() throws -> SecKey {
        let query: [String: Any] = [
            kSecClass as String:              kSecClassKey,
            kSecAttrKeyType as String:        kSecAttrKeyTypeECSECPrimeRandom,
            kSecAttrApplicationTag as String: keyTag,
            kSecAttrTokenID as String:        kSecAttrTokenIDSecureEnclave,
            kSecReturnRef as String:          true,
        ]
        var result: AnyObject?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        guard status == errSecSuccess else {
            throw SecureEnclaveError.keyNotFound
        }
        return result as! SecKey
    }

    /// Returns the public key bytes (uncompressed, 65 bytes).
    func publicKeyData() throws -> Data {
        let privateKey = try loadPrivateKey()
        var error: Unmanaged<CFError>?
        guard let pubKey = SecKeyCopyPublicKey(privateKey),
              let data = SecKeyCopyExternalRepresentation(pubKey, &error) as Data? else {
            throw error!.takeRetainedValue()
        }
        return data
    }

    /// Returns a hex wallet address derived from public key (Ethereum-style keccak256 last 20 bytes).
    func walletAddress() throws -> String {
        let pubData = try publicKeyData()
        // Drop the 0x04 prefix (uncompressed), take last 64 bytes, keccak256 → last 20
        let rawKey = pubData.dropFirst() // 64 bytes x,y
        let hash = SHA256.hash(data: rawKey) // simplified — in prod use keccak256
        let addr = hash.suffix(20).map { String(format: "%02x", $0) }.joined()
        return "0x" + addr
    }

    // ── Signing ───────────────────────────────────────────────────────────────

    /// Signs arbitrary data with the Secure Enclave key (ECDSA / P-256).
    func sign(data: Data) throws -> Data {
        let privateKey = try loadPrivateKey()
        var error: Unmanaged<CFError>?
        guard let sig = SecKeyCreateSignature(
            privateKey,
            .ecdsaSignatureMessageX962SHA256,
            data as CFData,
            &error
        ) as Data? else {
            throw error!.takeRetainedValue()
        }
        return sig
    }

    // ── Key deletion ──────────────────────────────────────────────────────────

    func deleteKey() {
        let query: [String: Any] = [
            kSecClass as String:              kSecClassKey,
            kSecAttrApplicationTag as String: keyTag,
        ]
        SecItemDelete(query as CFDictionary)
    }

    func hasKey() -> Bool {
        (try? loadPrivateKey()) != nil
    }
}

enum SecureEnclaveError: LocalizedError {
    case keyNotFound
    case signingFailed

    var errorDescription: String? {
        switch self {
        case .keyNotFound:   return "Wallet key not found in Secure Enclave"
        case .signingFailed: return "Failed to sign with Secure Enclave"
        }
    }
}
