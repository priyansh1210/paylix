/**
 * Submit a single VoucherRedeemer.redeemVoucher() tx for a voucher that was
 * issued by the backend. Used to bypass the backend relayer for testing.
 *
 * Required env: V_ID, V_SENDER, V_RECEIVER, V_AMOUNT, V_NONCE, V_EXPIRY, V_SIG
 */
require("dotenv").config({ path: require("path").resolve(__dirname, "../../.env"), override: true });
const { ethers } = require("hardhat");

const REDEEMER = process.env.VOUCHER_REDEEMER_ADDRESS;

async function main() {
  const v = {
    id:       process.env.V_ID,
    sender:   process.env.V_SENDER,
    receiver: process.env.V_RECEIVER,
    amount:   process.env.V_AMOUNT,
    nonce:    process.env.V_NONCE,
    expiry:   process.env.V_EXPIRY,
    signature: process.env.V_SIG.startsWith("0x") ? process.env.V_SIG : "0x" + process.env.V_SIG,
  };
  const idBytes = ethers.toUtf8Bytes(v.id);
  v.id = ethers.hexlify(idBytes.slice(0, 32));

  console.log("Voucher:", v);
  const redeemer = await ethers.getContractAt("VoucherRedeemer", REDEEMER);

  // Read-only pre-check
  const ok = await redeemer.verifySignature(v);
  console.log("verifySignature →", ok);
  if (!ok) throw new Error("Refusing to submit: signature would revert");

  const tx = await redeemer.redeemVoucher(v);
  console.log("tx:", tx.hash);
  const rcpt = await tx.wait();
  console.log("status:", rcpt.status, " gasUsed:", rcpt.gasUsed.toString(), " logs:", rcpt.logs.length);
}

main().catch((e) => { console.error(e); process.exit(1); });
