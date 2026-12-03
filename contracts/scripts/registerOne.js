/**
 * One-off: vault.register(USER) for a specific wallet.
 * USAGE: USER=0x... npx hardhat run scripts/registerOne.js --network amoy
 */
require("dotenv").config({ path: require("path").resolve(__dirname, "../../.env") });
const { ethers } = require("hardhat");

const VAULT = process.env.PAYMENT_VAULT_ADDRESS;
const USER  = process.env.USER_ADDRESS;

async function main() {
  if (!VAULT) throw new Error("PAYMENT_VAULT_ADDRESS not set");
  if (!USER)  throw new Error("USER_ADDRESS not set (USER_ADDRESS=0x... npx hardhat run ...)");

  const [signer] = await ethers.getSigners();
  console.log("Signer:", signer.address);
  console.log("Vault: ", VAULT);
  console.log("User:  ", USER);

  const vault = await ethers.getContractAt("PaymentVault", VAULT);

  const already = await vault.isRegistered(USER);
  if (already) {
    console.log("  user already registered — no-op");
    return;
  }

  const tx = await vault.register(USER);
  console.log("  register tx:", tx.hash);
  await tx.wait();
  console.log("  ✓ registered");
}

main().catch((err) => { console.error(err); process.exit(1); });
