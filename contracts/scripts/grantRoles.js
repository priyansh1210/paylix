const { ethers } = require("hardhat");

// Already deployed on Polygon Amoy
const ADDRESSES = {
  LCUToken:        "0x3DEe9E03b2502369B83E3bacFF9aE61F7FDC5998",
  PaymentVault:    "0x59c4d638901B027e1a9fB4007aE957Daec2469e9",
  VoucherRedeemer: "0xb5B26567b438FaE591D2eF438E2CdbcabF6ECA44",
};

async function main() {
  const [deployer] = await ethers.getSigners();
  const balance = await ethers.provider.getBalance(deployer.address);
  console.log("Deployer:", deployer.address);
  console.log("Balance:", ethers.formatEther(balance), "POL");

  const lcu   = await ethers.getContractAt("LCUToken",     ADDRESSES.LCUToken);
  const vault = await ethers.getContractAt("PaymentVault", ADDRESSES.PaymentVault);

  const MINTER_ROLE   = ethers.keccak256(ethers.toUtf8Bytes("MINTER_ROLE"));
  const BURNER_ROLE   = ethers.keccak256(ethers.toUtf8Bytes("BURNER_ROLE"));
  const REDEEMER_ROLE = ethers.keccak256(ethers.toUtf8Bytes("REDEEMER_ROLE"));

  // Check if already granted to avoid wasting gas
  const hasMinter = await lcu.hasRole(MINTER_ROLE, ADDRESSES.PaymentVault);
  const hasBurner = await lcu.hasRole(BURNER_ROLE, ADDRESSES.PaymentVault);
  const hasRedeemer = await vault.hasRole(REDEEMER_ROLE, ADDRESSES.VoucherRedeemer);

  if (!hasMinter) {
    console.log("Granting MINTER_ROLE to PaymentVault...");
    const tx = await lcu.grantRole(MINTER_ROLE, ADDRESSES.PaymentVault);
    await tx.wait();
    console.log("  ✓ MINTER_ROLE granted:", tx.hash);
  } else {
    console.log("  ✓ MINTER_ROLE already granted — skipping");
  }

  if (!hasBurner) {
    console.log("Granting BURNER_ROLE to PaymentVault...");
    const tx = await lcu.grantRole(BURNER_ROLE, ADDRESSES.PaymentVault);
    await tx.wait();
    console.log("  ✓ BURNER_ROLE granted:", tx.hash);
  } else {
    console.log("  ✓ BURNER_ROLE already granted — skipping");
  }

  if (!hasRedeemer) {
    console.log("Granting REDEEMER_ROLE to VoucherRedeemer...");
    const tx = await vault.grantRole(REDEEMER_ROLE, ADDRESSES.VoucherRedeemer);
    await tx.wait();
    console.log("  ✓ REDEEMER_ROLE granted:", tx.hash);
  } else {
    console.log("  ✓ REDEEMER_ROLE already granted — skipping");
  }

  console.log("\n=== All roles configured ===");
  console.log("LCUToken:        ", ADDRESSES.LCUToken);
  console.log("PaymentVault:    ", ADDRESSES.PaymentVault);
  console.log("VoucherRedeemer: ", ADDRESSES.VoucherRedeemer);
}

main().catch((err) => { console.error(err); process.exit(1); });
