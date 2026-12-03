// SPDX-License-Identifier: MIT
pragma solidity ^0.8.24;

import "@openzeppelin/contracts/access/AccessControl.sol";
import "@openzeppelin/contracts/utils/ReentrancyGuard.sol";
import "./LCUToken.sol";

/**
 * @title PaymentVault
 * @notice Manages on-chain LCU balances for Paylix users.
 *
 *  - Simulated bank: admin can credit 10,000 LCU to new users.
 *  - Tracks mainBalance (spendable) and pendingBalance (received offline, awaiting sync).
 *  - VoucherRedeemer is granted REDEEMER_ROLE and calls settlePending() after
 *    verifying offline voucher signatures.
 */
contract PaymentVault is AccessControl, ReentrancyGuard {
    bytes32 public constant REDEEMER_ROLE = keccak256("REDEEMER_ROLE");
    bytes32 public constant BANK_ROLE     = keccak256("BANK_ROLE");

    LCUToken public immutable lcu;

    // Initial simulated bank grant per user: 10,000 LCU (with 2 decimals = 1_000_000 units)
    uint256 public constant INITIAL_GRANT = 1_000_000;

    struct UserBalance {
        uint256 main;       // Freely spendable
        uint256 pending;    // Received via offline voucher, locked until redeemed
        bool    registered;
    }

    mapping(address => UserBalance) private _balances;

    event UserRegistered(address indexed user, uint256 grant);
    event PendingCredited(address indexed receiver, uint256 amount, bytes32 voucherId);
    event PendingSettled(address indexed receiver, uint256 amount);
    event OfflineDeducted(address indexed sender, uint256 amount, bytes32 voucherId);
    event Withdrawn(address indexed user, uint256 amount);

    constructor(address admin, address lcuToken) {
        _grantRole(DEFAULT_ADMIN_ROLE, admin);
        _grantRole(BANK_ROLE, admin);
        lcu = LCUToken(lcuToken);
    }

    // ─── Registration ────────────────────────────────────────────────────────

    /**
     * @notice Register a new user and credit the simulated 10,000 LCU bank grant.
     */
    function register(address user) external onlyRole(BANK_ROLE) {
        require(!_balances[user].registered, "PaymentVault: already registered");
        _balances[user].registered = true;
        _balances[user].main = INITIAL_GRANT;
        lcu.mint(user, INITIAL_GRANT);
        emit UserRegistered(user, INITIAL_GRANT);
    }

    // ─── Offline payment hooks ────────────────────────────────────────────────

    /**
     * @notice Deduct from sender's main balance when an offline voucher is issued.
     *         Called by backend after validating device and quota.
     */
    function deductForVoucher(
        address sender,
        uint256 amount,
        bytes32 voucherId
    ) external onlyRole(REDEEMER_ROLE) nonReentrant {
        require(_balances[sender].registered, "PaymentVault: not registered");
        require(_balances[sender].main >= amount, "PaymentVault: insufficient balance");
        unchecked { _balances[sender].main -= amount; }
        lcu.burn(sender, amount);
        emit OfflineDeducted(sender, amount, voucherId);
    }

    /**
     * @notice Credit receiver's pending balance when a voucher is presented.
     *         Funds are NOT immediately usable — locked until settlePending().
     */
    function creditPending(
        address receiver,
        uint256 amount,
        bytes32 voucherId
    ) external onlyRole(REDEEMER_ROLE) nonReentrant {
        require(_balances[receiver].registered, "PaymentVault: not registered");
        _balances[receiver].pending += amount;
        lcu.mint(receiver, amount);
        emit PendingCredited(receiver, amount, voucherId);
    }

    /**
     * @notice Move pending balance to main balance after voucher is fully verified.
     */
    function settlePending(
        address receiver,
        uint256 amount
    ) external onlyRole(REDEEMER_ROLE) nonReentrant {
        require(_balances[receiver].pending >= amount, "PaymentVault: insufficient pending");
        unchecked {
            _balances[receiver].pending -= amount;
            _balances[receiver].main    += amount;
        }
        emit PendingSettled(receiver, amount);
    }

    // ─── View ─────────────────────────────────────────────────────────────────

    function mainBalance(address user) external view returns (uint256) {
        return _balances[user].main;
    }

    function pendingBalance(address user) external view returns (uint256) {
        return _balances[user].pending;
    }

    function balanceOf(address user) external view returns (uint256 main, uint256 pending) {
        return (_balances[user].main, _balances[user].pending);
    }

    function isRegistered(address user) external view returns (bool) {
        return _balances[user].registered;
    }
}
