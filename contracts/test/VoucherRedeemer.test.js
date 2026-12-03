const { expect } = require("chai");
const { ethers } = require("hardhat");
const { time } = require("@nomicfoundation/hardhat-network-helpers");

describe("Paylix Smart Contracts", function () {
  let lcu, vault, redeemer;
  let admin, backendSigner, alice, bob;

  async function buildVoucher({ sender, receiver, amount, nonce, expiry, override = {} }) {
    const id = ethers.keccak256(ethers.randomBytes(32));
    const digest = ethers.keccak256(
      ethers.solidityPacked(
        ["bytes32", "address", "address", "uint256", "uint256", "uint256"],
        [id, sender.address, receiver.address, amount, nonce, expiry]
      )
    );
    const sig = await backendSigner.signMessage(ethers.getBytes(digest));
    return {
      id,
      sender:    sender.address,
      receiver:  receiver.address,
      amount,
      nonce,
      expiry,
      signature: sig,
      ...override,
    };
  }

  beforeEach(async function () {
    [admin, backendSigner, alice, bob] = await ethers.getSigners();

    const LCUToken = await ethers.getContractFactory("LCUToken");
    lcu = await LCUToken.deploy(admin.address);

    const PaymentVault = await ethers.getContractFactory("PaymentVault");
    vault = await PaymentVault.deploy(admin.address, await lcu.getAddress());

    // VoucherRedeemer is now a standalone verifier — no vault arg
    const VoucherRedeemer = await ethers.getContractFactory("VoucherRedeemer");
    redeemer = await VoucherRedeemer.deploy(admin.address, backendSigner.address);

    // Grant roles on LCU and Vault (still used in PaymentVault tests)
    const MINTER = ethers.keccak256(ethers.toUtf8Bytes("MINTER_ROLE"));
    const BURNER = ethers.keccak256(ethers.toUtf8Bytes("BURNER_ROLE"));
    await lcu.grantRole(MINTER, await vault.getAddress());
    await lcu.grantRole(BURNER, await vault.getAddress());

    // Register alice and bob (10,000 LCU each)
    await vault.connect(admin).register(alice.address);
    await vault.connect(admin).register(bob.address);
  });

  // ── PaymentVault ──────────────────────────────────────────────────────────

  describe("LCUToken / PaymentVault", function () {
    it("grants 10,000 LCU to registered users", async function () {
      const [main] = await vault.balanceOf(alice.address);
      expect(main).to.equal(1_000_000n); // 10,000 LCU × 100 (2 decimals)
    });

    it("prevents double registration", async function () {
      await expect(vault.connect(admin).register(alice.address))
        .to.be.revertedWith("PaymentVault: already registered");
    });
  });

  // ── VoucherRedeemer ───────────────────────────────────────────────────────

  describe("VoucherRedeemer", function () {
    const AMOUNT = 50_000n; // 500 LCU

    it("redeems a valid voucher and emits VoucherRedeemed", async function () {
      const expiry = (await time.latest()) + 3600;
      const voucher = await buildVoucher({ sender: alice, receiver: bob, amount: AMOUNT, nonce: 1, expiry });

      await expect(redeemer.connect(bob).redeemVoucher(voucher))
        .to.emit(redeemer, "VoucherRedeemed")
        .withArgs(voucher.id, alice.address, bob.address, AMOUNT, 1n);

      expect(await redeemer.isRedeemed(voucher.id)).to.equal(true);
      expect(await redeemer.nonceOf(alice.address)).to.equal(1n);
    });

    it("rejects replay attack (same voucher redeemed twice)", async function () {
      const expiry = (await time.latest()) + 3600;
      const voucher = await buildVoucher({ sender: alice, receiver: bob, amount: AMOUNT, nonce: 1, expiry });
      await redeemer.connect(bob).redeemVoucher(voucher);
      await expect(redeemer.connect(bob).redeemVoucher(voucher))
        .to.be.revertedWith("VoucherRedeemer: voucher already redeemed");
    });

    it("rejects expired voucher", async function () {
      const expiry = (await time.latest()) - 1;
      const voucher = await buildVoucher({ sender: alice, receiver: bob, amount: AMOUNT, nonce: 1, expiry });
      await expect(redeemer.connect(bob).redeemVoucher(voucher))
        .to.be.revertedWith("VoucherRedeemer: voucher expired");
    });

    it("rejects wrong nonce (out-of-order)", async function () {
      const expiry = (await time.latest()) + 3600;
      const voucher = await buildVoucher({ sender: alice, receiver: bob, amount: AMOUNT, nonce: 5, expiry });
      await expect(redeemer.connect(bob).redeemVoucher(voucher))
        .to.be.revertedWith("VoucherRedeemer: invalid nonce");
    });

    it("rejects tampered signature", async function () {
      const expiry = (await time.latest()) + 3600;
      const voucher = await buildVoucher({ sender: alice, receiver: bob, amount: AMOUNT, nonce: 1, expiry });
      const tampered = { ...voucher, amount: AMOUNT * 10n };
      await expect(redeemer.connect(bob).redeemVoucher(tampered))
        .to.be.revertedWith("VoucherRedeemer: invalid signature");
    });

    it("enforces nonce ordering across multiple vouchers", async function () {
      const expiry = (await time.latest()) + 3600;

      const v1 = await buildVoucher({ sender: alice, receiver: bob, amount: AMOUNT, nonce: 1, expiry });
      await redeemer.connect(bob).redeemVoucher(v1);

      const v2 = await buildVoucher({ sender: alice, receiver: bob, amount: AMOUNT, nonce: 2, expiry });
      await redeemer.connect(bob).redeemVoucher(v2);

      expect(await redeemer.nonceOf(alice.address)).to.equal(2n);
    });

    it("verifySignature helper returns true for valid voucher", async function () {
      const expiry = (await time.latest()) + 3600;
      const voucher = await buildVoucher({ sender: alice, receiver: bob, amount: AMOUNT, nonce: 1, expiry });
      expect(await redeemer.verifySignature(voucher)).to.equal(true);
    });
  });
});
