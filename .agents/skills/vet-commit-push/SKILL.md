---
name: vet-commit-push
description: Check this public env repository for changes, vet all outgoing content for secrets, then commit and push. Use for manual and weekly housekeeping runs.
---

> Check for any changes in here. The goal is to commit and push all the changes with one caveat:
> Anthropic is a public repository, so no secrets should go in there. No API keys and that kind of secrets. So any changes you commit, you need to vet for secrets, and then commit and push.

Run this workflow in the env checkout (`andreyvit/env` on GitHub). Treat everything pushed to it as public.

1. Check the current branch, its upstream, and the push URL. Fetch the upstream. Inspect tracked changes, unignored new files, and all commits ahead of the upstream. If there is nothing to commit or push, report that and stop. If the branch diverged or the destination is unclear, report it and preserve local work.
2. Review what would be published, including each outgoing commit and its message. A secret added and removed in a later commit would still be public. Look for API keys, tokens, passwords, private keys, credential files, and other private data. Keep ignored files ignored. Stage only reviewed files. Run `gitleaks git --staged --redact=100` on staged changes and `gitleaks git --redact=100 --log-opts="-m @{upstream}..HEAD"` on unpublished commits. If Gitleaks is missing, use a temporary install or an equivalent scanner. Review scanner hits without exposing their values.
3. If you find a secret or cannot finish vetting, leave affected files local and report the path and type without quoting the value. If an unpublished commit contains a secret, stop the push. Preserve local work and avoid rewriting history without approval.
4. Commit the vetted changes. Capture the commit SHA and scan the exact outgoing range from the fetched upstream to that SHA again before pushing. Push only that SHA to the checked upstream branch with a normal push and no tags. Verify the upstream ref and report the result, including anything left local.
