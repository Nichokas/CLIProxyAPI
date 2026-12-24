# Pull requests

Open every pull request against the fork, `Nichokas/CLIProxyAPI`, base `main`.
Never open one against `router-for-me/CLIProxyAPI`, even though it is the
fork's parent and the `upstream` remote.

- Make the fork the implicit target in every clone. Run this once and check it
  prints `Nichokas/CLIProxyAPI`:

  ```bash
  gh repo set-default Nichokas/CLIProxyAPI
  git remote set-url --push upstream no_push_to_upstream
  gh repo set-default --view
  ```

  `gh` and T3 Code's `pull_request_create` tool both pick the target repo from
  `gh repo set-default` (git config `remote.<name>.gh-resolved`). When that
  points at `upstream`, PRs open on the parent, and the T3 tool has no option
  to override it. T3 caches the result for up to 15 minutes, so restart T3
  after changing it. The second command makes `git push upstream` fail.
- With `gh`, always pass the repo: `gh pr create -R Nichokas/CLIProxyAPI --base main --head <branch>`.
- With the REST API, use `gh api repos/Nichokas/CLIProxyAPI/pulls -f base=main -f head=<branch> ...`.
- With any other PR tool, set the target repository to `Nichokas/CLIProxyAPI`.
- Push branches to `origin` (the fork). Never push to `upstream`.

Before you report a PR, check that its URL starts with
`https://github.com/Nichokas/CLIProxyAPI/pull/`. If it opened anywhere else,
close it and open it again on the fork.
