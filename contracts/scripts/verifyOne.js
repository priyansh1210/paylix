/**
 * Verifies a single voucher's signature on-chain (read-only).
 * USAGE: see env vars below.
 */
require("dotenv").config({ path: require("path").resolve(__dirname, "../../.env") });
const { ethers } = require("hardhat");

const REDEEMER = process.env.VOUCHER_REDEEMER_ADDRESS;

async function main() {
  const v = {
    id:       process.env.V_ID,        // 32-byte interpretation of UUID string
    sender:   process.env.V_SENDER,
    receiver: process.env.V_RECEIVER,
    amount:   process.env.V_AMOUNT,
    nonce:    process.env.V_NONCE,
    expiry:   process.env.V_EXPIRY,
    signature:process.env.V_SIG.startsWith("0x") ? process.env.V_SIG : "0x" + process.env.V_SIG,
  };

  // The on-chain id field is bytes32 = first 32 raw bytes of the UUID string.
  const idBytes = ethers.toUtf8Bytes(v.id);
  if (idBytes.length < 32) throw new Error("UUID too short for bytes32");
  v.id = ethers.hexlify(idBytes.slice(0, 32));

  console.log("Voucher:", v);

  const redeemer = await ethers.getContractAt("VoucherRedeemer", REDEEMER);
  const expectedSigner = await redeemer.backendSigner();
  console.log("Expected backendSigner:", expectedSigner);

  const ok = await redeemer.verifySignature(v);
  console.log("verifySignature →", ok);

  // Bonus: derive the digest the contract uses and recover off-chain
  const digest = ethers.solidityPackedKeccak256(
    ["bytes32","address","address","uint256","uint256","uint256"],
    [v.id, v.sender, v.receiver, v.amount, v.nonce, v.expiry]
  );
  const recovered = ethers.verifyMessage(ethers.getBytes(digest), v.signature);
  console.log("Off-chain recovered  :", recovered);
}

main().catch((e) => { console.error(e); process.exit(1); });
