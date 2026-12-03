/**
 * redeployRedeemer.js
 *
 * Deploys the updated VoucherRedeemer (now wired to PaymentVault — deduct +
 * credit + settle all happen atomically inside redeemVoucher) and rotates the
 * REDEEMER_ROLE on PaymentVault from the old contract to the new.
 *
 * Usage:
 *   npx hardhat run scripts/redeployRedeemer.js --network amoy
 *
 * Required env vars (from .env):
 *   DEPLOYER_PRIVATE_KEY, BACKEND_SIGNER_ADDRESS,
 *   POLYGON_AMOY_RPC, PAYMENT_VAULT_ADDRESS, VOUCHER_REDEEMER_ADDRESS (old)
 */
require("dotenv").config({ path: require("path").resolve(__dirname, "../../.env") });
const { ethers } = require("hardhat");

const OLD_REDEEMER   = process.env.VOUCHER_REDEEMER_ADDRESS;
const PAYMENT_VAULT  = process.env.PAYMENT_VAULT_ADDRESS;
const BACKEND_SIGNER = process.env.BACKEND_SIGNER_ADDRESS;

async function main() {
  const [deployer] = await ethers.getSigners();
  const balance = await ethers.provider.getBalance(deployer.address);
  console.log("Deployer:", deployer.address);
  console.log("Balance: ", ethers.formatEther(balance), "POL\n");

  if (!BACKEND_SIGNER) throw new Error("BACKEND_SIGNER_ADDRESS not set in .env");
  if (!PAYMENT_VAULT)  throw new Error("PAYMENT_VAULT_ADDRESS not set in .env");
  if (!OLD_REDEEMER)   throw new Error("VOUCHER_REDEEMER_ADDRESS (old) not set in .env");

  // ── 1. Deploy new VoucherRedeemer ────────────────────────────────────────
  console.log("Deploying new VoucherRedeemer (vault-wired)...");
  const VoucherRedeemer = await ethers.getContractFactory("VoucherRedeemer");
  const redeemer = await VoucherRedeemer.deploy(deployer.address, BACKEND_SIGNER, PAYMENT_VAULT);
  await redeemer.waitForDeployment();
  const newAddr = await redeemer.getAddress();
  console.log("  ✓ VoucherRedeemer deployed:", newAddr);

  // ── 2. Update REDEEMER_ROLE on PaymentVault ───────────────────────────────
  const vault = await ethers.getContractAt("PaymentVault", PAYMENT_VAULT);
  const REDEEMER_ROLE = ethers.keccak256(ethers.toUtf8Bytes("REDEEMER_ROLE"));

  // Grant to new
  console.log("\nGranting REDEEMER_ROLE to new VoucherRedeemer...");
  const grantTx = await vault.grantRole(REDEEMER_ROLE, newAddr);
  await grantTx.wait();
  console.log("  ✓ Granted:", grantTx.hash);

  // Revoke from old (so old contract can no longer call vault functions)
  const hasOld = await vault.hasRole(REDEEMER_ROLE, OLD_REDEEMER);
  if (hasOld) {
    console.log("Revoking REDEEMER_ROLE from old VoucherRedeemer...");
    const revokeTx = await vault.revokeRole(REDEEMER_ROLE, OLD_REDEEMER);
    await revokeTx.wait();
    console.log("  ✓ Revoked:", revokeTx.hash);
  } else {
    console.log("  (old redeemer did not have REDEEMER_ROLE — skipping revoke)");
  }

  // ── 3. Print summary ──────────────────────────────────────────────────────
  console.log("\n=== Deployment complete ===");
  console.log("Old VoucherRedeemer:", OLD_REDEEMER);
  console.log("New VoucherRedeemer:", newAddr);
  console.log("\nUpdate your .env:");
  console.log(`VOUCHER_REDEEMER_ADDRESS=${newAddr}`);
  console.log("\nUpdate grantRoles.js ADDRESSES.VoucherRedeemer to:", newAddr);
}

main().catch((err) => { console.error(err); process.exit(1); });
