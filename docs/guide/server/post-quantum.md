---
title: Post-quantum encryption
description: Matinee's HTTPS uses post-quantum key exchange with every app and browser that offers it, so recorded traffic stays private even from a future quantum computer.
since: v0.2.15
sidebar:
  order: 14
---

Someone who records your encrypted traffic today could, in principle, keep it until a large quantum computer exists and decrypt it then. Post-quantum encryption closes that door: the keys for each connection are agreed with a method that a quantum computer can't break.

Matinee does this by itself. There's nothing to turn on.

## Where it applies

- **Remote access.** When you [watch away from home](/docs/server/remote-access/) through Matinee's own remote access port, every connection uses a post-quantum key exchange (X25519MLKEM768, or its P-256 and P-384 versions) when the app or browser offers one. Devices that don't offer it yet still connect, with the classic method, so nothing stops working.
- **Your own domain behind a reverse proxy.** When Matinee sits behind a reverse proxy or a Kubernetes ingress that handles HTTPS, that proxy decides. See [Behind a reverse proxy](#behind-a-reverse-proxy).
- **Connections Matinee makes.** When Matinee fetches posters and details, checks for updates, or talks to Matinee Connect, it offers post-quantum encryption too, and uses it wherever the other side supports it.

At home over plain `http://` there's no encryption to upgrade; that traffic stays on your own network.

### What it doesn't change

The certificate that proves your server is yours is still signed the classic way, because Let's Encrypt and other public certificate authorities don't issue post-quantum certificates yet. That's fine for now: a signature only has to hold up while a connection is being made, so it can't be broken later from a recording. Matinee will move to post-quantum certificates once Let's Encrypt offers them.

### Not covered yet

A few parts of Matinee use encryption that has no post-quantum version yet. They'll follow when the standards and libraries they depend on do:

- **Playing games in the browser.** Game streams go over WebRTC, whose encryption (DTLS) only gets post-quantum key exchange with DTLS 1.3. Browsers are still adding that, and the WebRTC library Matinee uses doesn't support DTLS 1.3 yet. The Matinee page that starts a game, and everything else on it, still uses post-quantum HTTPS as above.
- **Playing a gaming PC through Sunshine.** Pairing with the PC and its picture and sound use the Moonlight protocol's own encryption (RSA and AES), which Sunshine decides. That traffic stays on your home network.
- **Mac app updates.** Updates are checked with an Ed25519 signature, as Sparkle (the Mac app's updater) does. Like a certificate, a signature only has to hold up when an update is installed, so recorded traffic isn't at risk; the update itself downloads over post-quantum HTTPS.
- **Matinee Connect's server key.** Matinee Connect only carries your server's address, signed with an Ed25519 key, over post-quantum HTTPS. The signature can't be broken later from a recording either.

## Which apps and browsers use it

| Device | Post-quantum |
| --- | --- |
| Chrome, Edge and other Chromium browsers (131 and later) | Yes |
| Firefox (132 and later) | Yes |
| Safari, and the iPhone, iPad, Apple TV and Mac apps, on version 26 and later | Yes |
| The Android phone, tablet and TV apps | Not yet: Android's own HTTPS doesn't offer it to apps |
| Samsung and LG TVs | Depends on the TV's built-in browser; most don't yet |

Devices that don't offer it are protected exactly as before.

## Check it in Settings

**Settings → Network → Post-quantum encryption** tells you whether your server uses it. Matinee checks for itself: it tests its own remote access port, and connects to its HTTPS address (the one set with `MATINEE_PUBLIC_URL`, and the one you opened Settings through) the way an up-to-date browser would. So when a reverse proxy sits in front, the card shows what that proxy really does.

![Settings showing post-quantum encryption on](../images/encryption-on.webp)

- **On:** everything it checked uses post-quantum encryption.
- **Partly on** or **Off:** an address marked **Standard** goes through a reverse proxy or ingress that doesn't use it yet. [Behind a reverse proxy](#behind-a-reverse-proxy) says how to turn it on.
- **Not in use:** you only reach the server over plain `http://` at home, so there's nothing to upgrade.
- **Couldn't check:** the server couldn't connect to its own address, for example because the name only works outside your network.

With remote access on, the card also says how many connections from away used it since the server started. If some didn't, they came from apps or browsers that don't offer it yet.

Hover over or tap the ⓘ next to the title for a short explanation of what it means.

![The explanation next to the title](../images/encryption-about.webp)

With [Prometheus metrics](/docs/server/server-health/) on, `matinee_remote_tls_handshakes_total` counts connections to the remote access port by key exchange, with a `post_quantum` label.

To check a connection yourself, open Matinee in Chrome away from home, open **Developer tools → Privacy and security**, and look at **Connection**: it says `X25519MLKEM768`. On a Mac with macOS 26, `nscurl --tls-diagnostics https://your-address` lists it too, and with OpenSSL 3.5 or later:

```sh
openssl s_client -connect matinee.example.com:443 -groups X25519MLKEM768 -tls1_3 </dev/null | grep group
```

prints `Negotiated TLS1.3 group: X25519MLKEM768`.

## Behind a reverse proxy

When a reverse proxy or ingress handles HTTPS for Matinee, post-quantum encryption depends on it, not on Matinee. Certificates from Let's Encrypt (through cert-manager or the proxy's own ACME) work unchanged; only the key exchange matters.

- **Traefik 3** and **Caddy 2.10 and later** use it by default. Don't set `curvePreferences` (Traefik) or `curves` (Caddy) unless the list starts with `X25519MLKEM768`.
- **nginx** and **HAProxy** use it when they're built with OpenSSL 3.5 or later; check with `nginx -V` or `haproxy -vv`. Leave `ssl_ecdh_curve` unset, or start it with `X25519MLKEM768`. On RHEL 9 and similar, also run `update-crypto-policies --set DEFAULT:PQ`.
- **Cloud load balancers and tunnels** that end HTTPS themselves have their own settings; look for "post-quantum" or "ML-KEM" in their documentation.

The [Kubernetes](/docs/server/kubernetes/) Helm chart's Ingress works the same way: whichever ingress controller serves it decides.
