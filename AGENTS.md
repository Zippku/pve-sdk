# Commit identity

Use `Zippku Network, LLC <contact@zippku.com>` as both author and committer
for Zippku changes, and as tagger for annotated tags. Preserve third-party
attribution, license notices, and accurate co-author trailers.

Before committing or tagging, check `git var GIT_AUTHOR_IDENT` and
`git var GIT_COMMITTER_IDENT`. Stop if either differs from the company identity.
Use repository-local settings; do not change the global Git identity.

Push branches and tags as `ZippkuBot` using its account SSH key. Do not use a
repository deploy key: GitHub Actions attributes its pushes to the admin who
added it. Never fall back to a personal credential. Sign with the separate
company signing key.
