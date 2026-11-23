---
id: F-005
title: Github Token Exposed In Build Logs
targets: [{scope: S-14}]
severity: high
evidence: [evidence/F-005-token.png]
---

## Description

During the pen test we found a Github token in the build logs of the
Javascript front end. The SQLi in F-003 used it too. The token is listed
on github.com and in the [GitHub Actions secrets](https://docs.github.com/actions).
The build step runs `github-cli auth login --with-token`, which logs it.

## Remediation

Rotate the token and mask it in GitHub Actions. For the rotation steps,
[click here](https://docs.github.com/authentication).

## Proof of Concept

![Github token in the build log](evidence/F-005-token.png)
