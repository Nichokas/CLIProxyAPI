# Pull requests

Open every pull request against the fork, `Nichokas/CLIProxyAPI`, base `main`.
Never open one against `router-for-me/CLIProxyAPI`, even though it is the
fork's parent and the `upstream` remote.

- With `gh`, always pass the repo: `gh pr create -R Nichokas/CLIProxyAPI --base main --head <branch>`.
- With the REST API, use `gh api repos/Nichokas/CLIProxyAPI/pulls -f base=main -f head=<branch> ...`.
- With any other PR tool, set the target repository to `Nichokas/CLIProxyAPI`.
- Push branches to `origin` (the fork). Never push to `upstream`.

Before you report a PR, check that its URL starts with
`https://github.com/Nichokas/CLIProxyAPI/pull/`. If it opened anywhere else,
close it and open it again on the fork.
