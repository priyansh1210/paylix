// SPDX-License-Identifier: MIT
pragma solidity ^0.8.24;

import "@openzeppelin/contracts/token/ERC20/ERC20.sol";
import "@openzeppelin/contracts/access/AccessControl.sol";

/**
 * @title LCUToken
 * @notice ERC-20 representing Local Currency Units (LCU) used within Paylix.
 *         Minting is restricted to the MINTER_ROLE (held by PaymentVault).
 *         Each new user receives 10,000 LCU as simulated bank balance on registration.
 */
contract LCUToken is ERC20, AccessControl {
    bytes32 public constant MINTER_ROLE = keccak256("MINTER_ROLE");
    bytes32 public constant BURNER_ROLE = keccak256("BURNER_ROLE");

    uint8 private constant _DECIMALS = 2; // 1 LCU = 100 units (like cents)

    constructor(address admin) ERC20("Local Currency Unit", "LCU") {
        _grantRole(DEFAULT_ADMIN_ROLE, admin);
        _grantRole(MINTER_ROLE, admin);
        _grantRole(BURNER_ROLE, admin);
    }

    function decimals() public pure override returns (uint8) {
        return _DECIMALS;
    }

    /**
     * @notice Mint LCU — called by PaymentVault on user registration or deposit.
     */
    function mint(address to, uint256 amount) external onlyRole(MINTER_ROLE) {
        _mint(to, amount);
    }

    /**
     * @notice Burn LCU — called by PaymentVault on withdrawal.
     */
    function burn(address from, uint256 amount) external onlyRole(BURNER_ROLE) {
        _burn(from, amount);
    }
}
