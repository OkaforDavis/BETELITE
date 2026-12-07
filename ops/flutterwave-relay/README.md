# Flutterwave relay (one fixed address)

Flutterwave only accepts API calls from addresses on its IP whitelist. Render
sends from a pool of 512 changing addresses, so Flutterwave keeps refusing
(403). This relay is a tiny proxy server with **one address that never
changes**. Every Flutterwave call from CrestArena goes through it.

- It only allows `api.flutterwave.com` (and `api.ipify.org`, so Admin can show the address).
- It only accepts Render's ranges (74.220.48.0/24, 74.220.56.0/24), with a password.
- Traffic to Flutterwave stays encrypted end to end: the relay can't read it.

## Set it up on Oracle Cloud (free)

1. Sign up at **cloud.oracle.com** ("Start for free"). Pick a home region near
   Lagos (e.g. *South Africa Central (Johannesburg)*) or *UK South (London)*.
   A card is needed to verify your identity. Always Free resources aren't charged.
2. **Create a server:** Menu → Compute → Instances → **Create instance**.
   - Name: `crest-relay`
   - Image: **Canonical Ubuntu 22.04** (or 24.04)
   - Shape: **VM.Standard.E2.1.Micro** (Always Free)
   - Networking: keep "Assign a public IPv4 address" ticked.
   - SSH keys: **Save private key** (keep it safe).
   - Click **Create** and wait until it says *Running*.
3. **Make the address permanent:** Instance → Attached VNICs → the VNIC →
   IPv4 addresses → ⋯ → Edit → **Reserved public IP** → create one. (The
   address then survives even if the server is rebuilt.)
4. **Open the port to Render only:** Instance → Subnet → Security lists →
   Default security list → **Add ingress rules**, twice:
   - Source CIDR `74.220.48.0/24`, protocol TCP, destination port `8888`
   - Source CIDR `74.220.56.0/24`, protocol TCP, destination port `8888`
5. **Install the relay:** on the instance page click **Cloud Shell** or
   connect with SSH (`ssh -i key.pem ubuntu@ADDRESS`), then run:

   ```
   curl -fsSL https://raw.githubusercontent.com/OkaforDavis/BETELITE/main/ops/flutterwave-relay/setup.sh | sudo bash
   ```

   It prints the address and the `FLUTTERWAVE_PROXY_URL`.
6. **Flutterwave:** Settings → IP Whitelisting → add the printed address.
7. **Render:** crestarena → Environment → add `FLUTTERWAVE_PROXY_URL` with the
   printed value → Save (Render restarts the app).
8. **Check:** Admin → Withdrawals shows **"Fixed address"** with the relay's
   address, and the logs stop showing `[FLUTTERWAVE] ... 403`.

To undo, delete `FLUTTERWAVE_PROXY_URL` in Render: calls go direct again.
