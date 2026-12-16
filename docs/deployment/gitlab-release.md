# GitLab release path

This repository includes `.gitlab-ci.yml` so releases do not depend on GitHub
Actions or GitHub billing.

## One-time setup

1. Create a public project on GitLab and mirror or push this repository to it.
2. Keep the repository public so the standard public-project CI path remains
   available.
3. Push a version tag:

```sh
git remote add gitlab https://gitlab.com/<account>/edgebridge.git
git push gitlab main
git push gitlab v0.1.0
```

The tag pipeline builds the Linux Controller, Linux Agent and Windows Agent,
packages the Linux/Windows installer scripts and documentation, calculates
`SHA256SUMS`, and creates a GitLab Release with downloadable assets.

The VPS deployment remains independent: use `deploy/vps/update.sh` after
reviewing a tagged checkout. No GitHub Actions runner is required.
