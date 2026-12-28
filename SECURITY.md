# Security

## Report a problem

Please do not open a public issue. Use
[Report a vulnerability](https://github.com/raflyherdianto/myvm/security/advisories/new), which
only the maintainers can read. Say which version you use, what an attacker can do, and how to
repeat it. Leave out real tokens, keys and addresses.

Fixes go into the newest version only, so please update before you report.

## What each part can do

| Someone who controls | can | cannot |
|---|---|---|
| your login, but no code of a VM | see everything on the page | change anything on a VM, or log in without the authenticator code |
| the VM that hosts MyVM | see and change what the page shows, and act on another VM while you have it open | open a VM without its code, go above the mode set on that VM, or read a terminal whose fingerprint you compared |
| the container of an agent | use the Docker requests that the mode of that VM allows, and reach its SSH server | create or remove containers, run commands in them, or stop protected ones |

Whoever has root on a VM, or may use Docker there, controls that VM and its agent. MyVM does not
protect against that.

## What you should know

- The hub delivers the page. Someone who controls it could deliver another page, which then
  asks for your private key. If that matters to you, use a key for MyVM that only works on the
  VMs you open with it, with a passphrase, and keep the mode at `monitor` where you need no more.
- Only the tunnel belongs on the network `myvm-web`. MyVM believes what it says about the
  address of a visitor.
- `.env` holds every secret of the installation. `myvm.sql` holds the data, with the tokens in
  it encrypted by the key in `.env`.
- Logs of containers pass through the hub. Known kinds of secrets are masked on the VM, but an
  app can write a secret in a way that no filter knows.
