# Desktop release setup

NaKube desktop releases use the `desktop-v` tag prefix. Release Please opens the desktop release PR and creates the draft release/tag when that PR merges. The workflow builds signed update artifacts for macOS, Windows, and Linux, uploads every file to the matching GitHub Release, and publishes that release. Update manifests and archives stay on GitHub; there is no R2 or other object-storage dependency.

The GitHub repository must remain public. Installed apps check GitHub Releases without user credentials, so a private repository cannot serve their updates.

## One-time update key

Generate the Ed25519 key pair once:

```sh
mkdir -p .release-keys
go tool mygo keygen -o .release-keys
```

`.release-keys/` is ignored by Git. Keep `mygo-update.key` in a password manager as well. Losing it strands installed apps on their current update chain; leaking it lets someone sign malicious updates.

## GitHub environment

Create the `desktop-release` environment in **Settings → Environments**, then add these secrets and variables. Environment-level entries are preferred because `.github/workflows/desktop-release.yml` runs packaging in that environment; repository-level entries also resolve when no environment entry shadows them. Configure the separate repository-level `RELEASE_PLEASE_TOKEN` using [`docs/release-automation.md`](release-automation.md).

### Secrets

| Name | Value |
|---|---|
| `DESKTOP_UPDATE_PRIVATE_KEY` | Exact contents of `.release-keys/mygo-update.key` |
| `MACOS_CERTIFICATE` | Base64 of the exported `.p12` containing the **Developer ID Application** certificate and private key |
| `MACOS_CERTIFICATE_PASSWORD` | Password of that `.p12` |
| `APPLE_API_KEY_P8` | Exact contents of the App Store Connect API key `.p8` used for notarization |

### Variables

| Name | Example |
|---|---|
| `DESKTOP_UPDATE_PUBLIC_KEY` | Exact contents of `.release-keys/mygo-update.pub` |
| `MACOS_SIGNING_IDENTITY` | `Developer ID Application: Your Name (TEAMID)` |
| `APPLE_API_KEY_ID` | The key ID shown in App Store Connect |
| `APPLE_API_ISSUER` | The issuer ID shown in App Store Connect |

Find the signing identity on a Mac that has the certificate:

```sh
security find-identity -v -p codesigning
```

Export the certificate plus its private key from Keychain Access as a `.p12`, then store it and the other values with `gh` from the repository root:

```sh
base64 -i certificate.p12 | gh secret set MACOS_CERTIFICATE --env desktop-release
gh secret set MACOS_CERTIFICATE_PASSWORD --env desktop-release
gh secret set APPLE_API_KEY_P8 --env desktop-release < AuthKey_KEYID.p8
gh secret set DESKTOP_UPDATE_PRIVATE_KEY --env desktop-release < .release-keys/mygo-update.key

gh variable set DESKTOP_UPDATE_PUBLIC_KEY --env desktop-release < .release-keys/mygo-update.pub
gh variable set MACOS_SIGNING_IDENTITY --env desktop-release \
  --body 'Developer ID Application: Your Name (TEAMID)'
gh variable set APPLE_API_KEY_ID --env desktop-release --body 'KEYID'
gh variable set APPLE_API_KEY_ISSUER --env desktop-release --body '00000000-0000-0000-0000-000000000000'
```

Remove the local `.p12` after verifying the secret. Keep `.release-keys/mygo-update.key` only in approved secret storage.

## Apple notarization credentials

Create the App Store Connect API key in **App Store Connect → Users and Access → Integrations → App Store Connect API**. Download the `.p8` once, record its key ID and the issuer ID, and use a key whose role permits notarization for the Developer ID team.

The workflow stores those credentials in a temporary runner keychain as the `nakube-release` profile, signs the app and disk image, notarizes them, staples the ticket, then verifies `codesign` and `xcrun stapler` before upload.

## Cutting a release

Desktop versions are release-managed. Do not edit `version` in `mygo.json` or push a `desktop-vX.Y.Z` tag manually for a normal release.

1. Merge desktop work to `main` using Conventional Commits.
2. Release Please opens or updates `chore(main): release desktop X.Y.Z`, changing `mygo.json`, `CHANGELOG.md`, and `.release-please-manifest.json`.
3. Review and merge that PR. Release Please creates a draft `desktop-vX.Y.Z` release/tag.
4. The same **Release** workflow validates that the tag is on `main` and matches `mygo.json`, builds all platforms, validates that every update URL points at `github.com/<owner>/<repo>/releases/download/desktop-vX.Y.Z/`, uploads assets before their manifests, and publishes the release with “latest” disabled so iOS releases remain independent.

Desktop release runs are serialized, and publication stops if an equal or newer desktop release is already published. For an existing tag whose first run failed before publication, rerun without creating a new tag:

```sh
gh workflow run desktop-release.yml -f tag=desktop-vX.Y.Z
```

A published release is immutable to this workflow: reruns stop instead of replacing assets that installed apps may already have checked.

## Produced files

- macOS universal: `NaKube.app` inside `nakube-X.Y.Z.dmg`, plus the signed update archive and manifest.
- Windows x64: `nakube-setup-X.Y.Z-amd64.exe`, plus the signed update archive and manifest. Windows is not code-signed yet, so SmartScreen can warn.
- Linux x64: `.deb`, archive, `install.sh`, plus the signed update archive and manifest.
- Shared: `SHA256SUMS`, delta updates when earlier desktop releases exist, and `install.ps1` for Windows.

`install.sh` and the app updater resolve the newest non-draft, non-prerelease release whose tag starts with `desktop-v`; `ios-v` releases do not affect desktop updates.

## Local release build check

With the same environment variables present, build all three platforms from a Mac:

```sh
scripts/release.sh
```

Or build one platform:

```sh
scripts/release.sh darwin/universal
scripts/release.sh windows/amd64
scripts/release.sh linux/amd64
```

The script temporarily injects update signing, GitHub release, macOS signing/notarization, and Linux packaging settings into `mygo.json`, then restores the file. It never commits or stores the private update key. Windows and Linux packaging normally run on Ubuntu in CI; local cross-packaging can require extra tools such as NSIS.
