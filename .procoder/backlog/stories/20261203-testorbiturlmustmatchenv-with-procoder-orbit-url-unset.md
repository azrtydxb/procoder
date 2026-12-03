# `TestOrbitURLMustMatchEnv`: with `PROCODER_ORBIT_URL` unset, differing from `orbit_url` in `config.toml`, carrying userinfo (`https://orbit.azrty.com@evil.example`), or a non-loopback `http` URL, every Orbit-mode command exits 1; a 302 from the test server to another origin is not followed; `https://Orbit.azrty.com/` and `https://orbit.azrty.com:443` match `https://orbit.azrty.com` and the `httptest` server records zero requests — fails if any request carries the token.

Status: open
Created: 2026-12-03
Epic: orbit-backend
Sprint: -

## Description

[S-2] The agent token goes only where the environment says. `PROCODER_ORBIT_URL` must be set and equal `orbit_url` after normalisation (scheme/host case, default port, trailing slash). URLs with userinfo, query or fragment are refused, and no redirect to another origin is followed. This stops a repository-file edit from sending the token to another host. Done: every Orbit-mode command refuses before its first request when the binding fails.

## Acceptance criteria

<!-- Each criterion is testable. Check a box ONLY when it is verifiably
     true — the closer will ask for the evidence. -->

- [ ] `TestOrbitURLMustMatchEnv`: with `PROCODER_ORBIT_URL` unset, differing from `orbit_url` in `config.toml`, carrying userinfo (`https://orbit.azrty.com@evil.example`), or a non-loopback `http` URL, every Orbit-mode command exits 1; a 302 from the test server to another origin is not followed; `https://Orbit.azrty.com/` and `https://orbit.azrty.com:443` match `https://orbit.azrty.com` and the `httptest` server records zero requests — fails if any request carries the token.

## Evidence

<!-- Filled at close time: the commands run and what their output proved,
     one line per criterion. Empty evidence keeps the story open. -->
