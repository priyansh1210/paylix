require("dotenv").config({ path: require("path").resolve(__dirname, "../../.env") });
const { ethers } = require("ethers");

const key = process.env.BACKEND_SIGNER_PRIVATE_KEY;
const w = new ethers.Wallet(key.startsWith("0x") ? key : "0x" + key);
console.log("BACKEND_SIGNER_PRIVATE_KEY derives to:", w.address);
console.log(".env BACKEND_SIGNER_ADDRESS         :", process.env.BACKEND_SIGNER_ADDRESS);
console.log("match:", w.address.toLowerCase() === (process.env.BACKEND_SIGNER_ADDRESS || "").toLowerCase());
