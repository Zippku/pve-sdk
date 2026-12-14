# Commit identity

Use `Zippku Network, LLC <contact@zippku.com>` as both author and committer
for Zippku changes, and as tagger for annotated tags. Preserve third-party
attribution, license notices, and accurate co-author trailers.

Before committing or tagging, check `git var GIT_AUTHOR_IDENT` and
`git var GIT_COMMITTER_IDENT`. Stop if either differs from the company identity.
Use repository-local settings; do not change the global Git identity.
Publish using an organization-approved credential for this repository.
Never fall back to a personal account or SSH key. Sign with the company key.
