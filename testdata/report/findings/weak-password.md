---
id: F-004
title: Weak pasword policy on the SSO portal
targets: [{scope: S-12}]
severity: medium
evidence: [evidence/F-004-reset.png]
---

## Description

The SSO portal at sso.acme-web01.acme.local accepts six-character passwords.
We found it with nmap and Burp Suite while testing for SSRF and IDOR, and
confirmed it against <https://10.0.0.5/reset> with ffuf.

## Remediation

Require at least 12 characters, as OWASP ASVS asks.

## Proof of concept

![pasword reset screan](evidence/F-004-reset.png)
