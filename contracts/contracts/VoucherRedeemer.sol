// SPDX-License-Identifier: MIT
pragma solidity ^0.8.24;

import "@openzeppelin/contracts/access/AccessControl.sol";
import "@openzeppelin/contracts/utils/ReentrancyGuard.sol";
import "@openzeppelin/contracts/utils/cryptography/ECDSA.sol";
import "@openzeppelin/contracts/utils/cryptography/MessageHashUtils.sol";

interface IPaymentVault {
    function deductForVoucher(address sender, uint256 amount, bytes32 voucherId) external;
    function creditPending(address receiver, uint256 amount, bytes32 voucherId) external;
    function settlePending(address receiver, uint256 amount) external;
}

/**
 * @title VoucherRedeemer
 * @notice On-chain verifier and settlement entry-point for Paylix offline payment vouchers.
 *
 * Security guarantees:
 *  1. Signature authenticity  — voucher must be signed by the backend SIGNER key.
 *  2. Nonce ordering          — per-sender nonces must arrive in strict sequence.
 *  3. Replay prevention       — each voucherId may only be redeemed once.
 *  4. Expiry enforcement      — vouchers expire after a server-set deadline.
 *  5. Max-5 offline limit     — enforced off-chain; on-chain records nonce for audit.
 *
 * Flow:
 *  Receiver scans QR → backend credits pending (DB) → backend relayer calls
 *  redeemVoucher() → contract verifies, then atomically calls the PaymentVault
 *  to deduct sender's main, credit receiver's pending, and settle pending → main
 *  → VoucherRedeemed event fires → listener mirrors the settlement into Postgres.
 */
contract VoucherRedeemer is AccessControl, ReentrancyGuard {
    using ECDSA for bytes32;

    bytes32 public constant SIGNER_MANAGER_ROLE = keccak256("SIGNER_MANAGER_ROLE");

    // The backend's ECDSA signing key (public address only stored on-chain)
    address public backendSigner;

    // PaymentVault that holds on-chain LCU balances (deduct/credit/settle target)
    IPaymentVault public immutable vault;

    // voucherId → redeemed
    mapping(bytes32 => bool) private _usedVouchers;

    // sender address → last used nonce (starts at 0; first valid nonce is 1)
    mapping(address => uint256) private _nonces;

    // ─── Voucher struct (matches backend signed payload) ──────────────────────

    struct Voucher {
        bytes32 id;          // First 32 bytes of the UUID string
        address sender;      // Offline payer wallet address
        address receiver;    // Payee wallet address
        uint256 amount;      // LCU amount (in base units, 2 decimals)
        uint256 nonce;       // Per-sender monotonic counter
        uint256 expiry;      // Unix timestamp
        bytes   signature;   // Backend ECDSA signature over the above fields
    }

    event VoucherRedeemed(
        bytes32 indexed voucherId,
        address indexed sender,
        address indexed receiver,
        uint256 amount,
        uint256 nonce
    );
    event SignerUpdated(address oldSigner, address newSigner);

    constructor(address admin, address _backendSigner, address _vault) {
        require(_vault != address(0), "VoucherRedeemer: zero vault");
        _grantRole(DEFAULT_ADMIN_ROLE, admin);
        _grantRole(SIGNER_MANAGER_ROLE, admin);
        backendSigner = _backendSigner;
        vault = IPaymentVault(_vault);
        emit SignerUpdated(address(0), _backendSigner);
    }

    // ─── Core redemption ─────────────────────────────────────────────────────

    /**
     * @notice Redeem an offline voucher. Verifies all security constraints and
     *         emits VoucherRedeemed for the backend event listener to settle.
     * @dev Anyone (typically the backend relayer) can submit, but the signature
     *      must be from the trusted backend signer and match all fields exactly.
     */
    function redeemVoucher(Voucher calldata v) external nonReentrant {
        // 1. Expiry check
        require(block.timestamp <= v.expiry, "VoucherRedeemer: voucher expired");

        // 2. Replay check
        require(!_usedVouchers[v.id], "VoucherRedeemer: voucher already redeemed");

        // 3. Nonce ordering — must be exactly lastNonce + 1
        uint256 expectedNonce = _nonces[v.sender] + 1;
        require(v.nonce == expectedNonce, "VoucherRedeemer: invalid nonce");

        // 4. Signature verification — backend signed the voucher hash
        bytes32 digest = _voucherDigest(v);
        address recovered = MessageHashUtils.toEthSignedMessageHash(digest).recover(v.signature);
        require(recovered == backendSigner, "VoucherRedeemer: invalid signature");

        // 5. State updates (mark used + advance nonce before external calls)
        _usedVouchers[v.id] = true;
        _nonces[v.sender]   = v.nonce;

        // 6. On-chain settlement via PaymentVault — deduct sender's main,
        //    credit + immediately settle receiver's pending → main.
        vault.deductForVoucher(v.sender, v.amount, v.id);
        vault.creditPending(v.receiver, v.amount, v.id);
        vault.settlePending(v.receiver, v.amount);

        // 7. Emit event — backend listener mirrors the settlement into Postgres.
        emit VoucherRedeemed(v.id, v.sender, v.receiver, v.amount, v.nonce);
    }

    // ─── View helpers ─────────────────────────────────────────────────────────

    function isRedeemed(bytes32 voucherId) external view returns (bool) {
        return _usedVouchers[voucherId];
    }

    function nonceOf(address sender) external view returns (uint256) {
        return _nonces[sender];
    }

    function verifySignature(Voucher calldata v) external view returns (bool) {
        bytes32 digest = _voucherDigest(v);
        address recovered = MessageHashUtils.toEthSignedMessageHash(digest).recover(v.signature);
        return recovered == backendSigner;
    }

    // ─── Admin ────────────────────────────────────────────────────────────────

    function updateBackendSigner(address newSigner) external onlyRole(SIGNER_MANAGER_ROLE) {
        require(newSigner != address(0), "VoucherRedeemer: zero address");
        emit SignerUpdated(backendSigner, newSigner);
        backendSigner = newSigner;
    }

    // ─── Internal ─────────────────────────────────────────────────────────────

    /**
     * @dev Canonical hash of the voucher fields that the backend signs.
     *      Must match the backend's Go signing logic exactly.
     */
    function _voucherDigest(Voucher calldata v) internal pure returns (bytes32) {
        return keccak256(abi.encodePacked(
            v.id,
            v.sender,
            v.receiver,
            v.amount,
            v.nonce,
            v.expiry
        ));
    }
}
