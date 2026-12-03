/**
 * Call VoucherRedeemer.updateBackendSigner(NEW) so the deployed contract trusts
 * the address that BACKEND_SIGNER_PRIVATE_KEY actually derives to.
 */
require("dotenv").config({ path: require("path").resolve(__dirname, "../../.env"), override: true });
const { ethers } = require("hardhat");

const REDEEMER = process.env.VOUCHER_REDEEMER_ADDRESS;
const NEW = process.env.BACKEND_SIGNER_ADDRESS;

async function main() {
  const [signer] = await ethers.getSigners();
  const redeemer = await ethers.getContractAt("VoucherRedeemer", REDEEMER);

  const current = await redeemer.backendSigner();
  console.log("Current backendSigner:", current);
  console.log("New backendSigner    :", NEW);

  if (current.toLowerCase() === NEW.toLowerCase()) {
    console.log("  already correct — no-op");
    return;
  }

  const tx = await redeemer.updateBackendSigner(NEW);
  console.log("tx:", tx.hash);
  await tx.wait();
  console.log("  ✓ rotated");
}

main().catch((e) => { console.error(e); process.exit(1); });
