---
id: F-006
title: Credentials captured on the internal network
targets: [{scope: S-20}]
severity: critical
evidence: [evidence/F-006-capture.txt, evidence/F-006-responder.png]
---

## Description

Poisoned name lookups gave us password hashes for domain users, and the
database connection string in the wiki holds a password.

## Remediation

Turn off LLMNR and NetBIOS name resolution, and move the password to a vault.

## Proof of concept

```http
GET /wiki/db HTTP/1.1
Authorization: Basic YWRtaW46UzNjcjN0UGFzcw==
```

The wiki page reads `postgres://admin:Pr0dPassw0rd!@db.acme.local:5432/app`. <!-- gitleaks:allow -->

![captured hashes](evidence/F-006-responder.png)
