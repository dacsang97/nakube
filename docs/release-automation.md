# Release automation

Release Please watches `main` and keeps two independent release lanes. Commits must use Conventional Commits because those messages determine the next semantic version and release notes.

| Lane | Package path | Version source | Release tag | Release result |
|---|---|---|---|---|
| Desktop | `.` | `version` in `mygo.json` | `desktop-vX.Y.Z` | Draft release, then the desktop workflow adds artifacts and publishes it |
| iOS | `ios` | `MARKETING_VERSION` in the Xcode project | `ios-vX.Y.Z` | Published, non-latest GitHub Release; Xcode Cloud builds the tag |

Desktop packaging ignores commits that only touch `ios/`; iOS considers commits touching `ios/`. A commit touching shared files can appear in both lanes when it genuinely affects both.

## Release flow

1. Merge work to `main` with `feat:`, `fix:`, or another Conventional Commit type.
2. The **Release** workflow runs Release Please. It opens or updates one release PR per lane:
   - `chore(main): release desktop X.Y.Z`
   - `chore(main): release ios X.Y.Z`
3. Review the generated changelog and version files in that lane's PR. Merging it is the release approval.
4. For desktop, Release Please creates the draft `desktop-vX.Y.Z` release and tag. The same workflow validates the tag, builds macOS/Windows/Linux artifacts, uploads assets before update manifests, and publishes the release.
5. For iOS, Release Please publishes the `ios-vX.Y.Z` GitHub Release and creates its tag. The workflow validates the tag and Xcode project version. Xcode Cloud owns compilation, signing, archival, and distribution.

Do not create normal `desktop-vX.Y.Z` or `ios-vX.Y.Z` tags manually after this automation is enabled. Re-run a failed desktop packaging run with:

```sh
gh workflow run desktop-release.yml -f tag=desktop-vX.Y.Z
```

The desktop release remains immutable after publication; reruns stop rather than replacing assets.

## Release Please token

Configure `RELEASE_PLEASE_TOKEN` as a **repository or organization secret**, not in the `desktop-release` environment: the Release Please job does not run in that environment.

Use a fine-grained personal access token limited to this repository with read/write access to:

- Contents
- Pull requests
- Issues

A classic PAT with the `repo` scope also works. Store it without printing the value again:

```sh
gh secret set RELEASE_PLEASE_TOKEN
```

The workflow falls back to `GITHUB_TOKEN` when the secret is absent. The fallback can create releases, but GitHub does not start normal CI checks for PRs created with `GITHUB_TOKEN`; use the PAT when branch protection or review checks must run on release PRs.

## Overriding a calculated version

Release Please calculates versions from commit types. For an exceptional explicit version, add a trailer to the commit that should select it:

```text
Release-As: 1.2.3
```

Use this sparingly. After the exceptional release is merged, normal Conventional Commit calculation resumes.
