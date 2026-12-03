/**
 * Quick balance check for two users in PaymentVault.
 * USAGE: A=0x... B=0x... npx hardhat run scripts/checkBalances.js --network amoy
 */
require("dotenv").config({ path: require("path").resolve(__dirname, "../../.env") });
const { ethers } = require("hardhat");

const VAULT = process.env.PAYMENT_VAULT_ADDRESS;
const A = process.env.A;
const B = process.env.B;

async function main() {
  const vault = await ethers.getContractAt("PaymentVault", VAULT);
  for (const [label, addr] of [["A", A], ["B", B]]) {
    if (!addr) continue;
    const [main, pending] = await vault.balanceOf(addr);
    const reg = await vault.isRegistered(addr);
    console.log(`${label} ${addr}: registered=${reg}  main=${main}  pending=${pending}`);
  }
}

main().catch((err) => { console.error(err); process.exit(1); });
