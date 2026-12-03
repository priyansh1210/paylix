const { ethers } = require("hardhat");

async function main() {
  const [deployer] = await ethers.getSigners();
  console.log("Deploying with:", deployer.address);
  console.log("Balance:", ethers.formatEther(await ethers.provider.getBalance(deployer.address)), "MATIC");

  // 1. Deploy LCUToken
  const LCUToken = await ethers.getContractFactory("LCUToken");
  const lcu = await LCUToken.deploy(deployer.address);
  await lcu.waitForDeployment();
  console.log("LCUToken deployed:", await lcu.getAddress());

  // 2. Deploy PaymentVault
  const PaymentVault = await ethers.getContractFactory("PaymentVault");
  const vault = await PaymentVault.deploy(deployer.address, await lcu.getAddress());
  await vault.waitForDeployment();
  console.log("PaymentVault deployed:", await vault.getAddress());

  // 3. Deploy VoucherRedeemer
  //    backendSigner is the Go backend's signing key address (set in .env)
  const backendSigner = process.env.BACKEND_SIGNER_ADDRESS || deployer.address;
  const VoucherRedeemer = await ethers.getContractFactory("VoucherRedeemer");
  const redeemer = await VoucherRedeemer.deploy(
    deployer.address,
    await vault.getAddress(),
    backendSigner
  );
  await redeemer.waitForDeployment();
  console.log("VoucherRedeemer deployed:", await redeemer.getAddress());

  // 4. Grant roles
  //    LCUToken: grant MINTER + BURNER to PaymentVault
  const MINTER_ROLE = ethers.keccak256(ethers.toUtf8Bytes("MINTER_ROLE"));
  const BURNER_ROLE = ethers.keccak256(ethers.toUtf8Bytes("BURNER_ROLE"));
  await lcu.grantRole(MINTER_ROLE, await vault.getAddress());
  await lcu.grantRole(BURNER_ROLE, await vault.getAddress());
  console.log("Granted MINTER + BURNER roles to PaymentVault");

  //    PaymentVault: grant REDEEMER_ROLE to VoucherRedeemer
  const REDEEMER_ROLE = ethers.keccak256(ethers.toUtf8Bytes("REDEEMER_ROLE"));
  await vault.grantRole(REDEEMER_ROLE, await redeemer.getAddress());
  console.log("Granted REDEEMER_ROLE to VoucherRedeemer");

  console.log("\n=== Deployment complete ===");
  console.log({
    LCUToken:        await lcu.getAddress(),
    PaymentVault:    await vault.getAddress(),
    VoucherRedeemer: await redeemer.getAddress(),
  });
}

main().catch((err) => { console.error(err); process.exit(1); });
