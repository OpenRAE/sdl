# Native artifact tooling

The Go release command prepares the SDL module and its `raes-mcp` executable.
Release Please and the publisher run only on `main`.
[ADR-107](../../decisions/adrs/adr-107-artifact-promotion-and-release-admission.md) defines admission and publication authority.
The [design](../../decisions/issue-1802-go-release-design.md) defines the artifact and evidence contracts.
The [case inventory](go-release-case-inventory.md) records the coverage of the earlier Python release cases.

## Commands and inputs

Build the tooling command from the protected workflow revision:

```sh
go -C implementations/tooling/go build -trimpath -o /tmp/releaseevidence ./cmd/releaseevidence
```

`releaseevidence build-sdl` accepts these flags:

| Flag | Meaning |
| --- | --- |
| `--repo-root` | Trusted tooling, release profile and policy checkout |
| `--candidate-root` | Git repository containing the candidate object; defaults to `--repo-root` |
| `--source-sha` | Exact 40-character candidate commit SHA |
| `--release-tag` | `implementations/go/v0.MINOR.PATCH` or `implementations/go/v1.MINOR.PATCH` |
| `--release-id` | Numeric GitHub Release ID; absent for a dry run |
| `--distribution-dir` | New output directory whose parent exists |
| `--evidence-dir` | New evidence directory whose parent exists |

The command reads only the named GitHub context fields: repository, workflow ref, workflow SHA, run ID and attempt.
The candidate SHA comes from `--source-sha`.
The workflow resolves it independently and requires it to belong to the protected workflow history.
The builder archives Git objects at that SHA; uncommitted candidate files do not supply source bytes.

The sole release target is Linux amd64, with CGO disabled and the reviewed Go toolchain.
The hosted workflow uses `ubuntu-24.04`.
Other development profiles do not establish release support.
The executable uses the tag's version through its linker setting.
Its `raes_reference_manifests` tool must report that version.
The `serverInfo.version` field has the separate version of the MCP server.

The build produces two archives, two CycloneDX 1.6 SBOMs, `build-inventory.json` and `release-evidence-index.json`.
The binary archive includes the executable, project license and upstream license and notice texts.
The source archive includes the current product module, its embedded corpus, contracts, specifications and project notices.
A separate extraction must reproduce the executable byte for byte.
The executable extracted from the binary archive must pass real MCP initialization, tool-list and tool-call checks.

The smoke runs in a Bubblewrap sandbox with private filesystem and process namespaces.
Only the executable is mounted from the host, read-only.
Missing or unavailable isolation causes refusal; there is no direct-execution fallback.

`releaseevidence verify-sdl` accepts the same source, tag, Release ID and output-directory selectors.
It uses `/usr/bin/gh attestation verify` from the hosted runner.
It requires authenticated provenance for all six files, including the index.
The expected candidate SHA, workflow revision and current run remain separate values.
The certificate identifies the protected workflow revision; the signed SLSA predicate binds the candidate and run.
The source reference in the predicate must name the branch of the protected workflow.

The `workflow_ref` value in the index names the workflow that started the run. The certificate names the workflow that signed.

`--emit-subjects PATH` applies only to verification.
The path must be new, and its parent must exist without symbolic links.
Complete admission creates one atomic `assets=JSON` line with all six names, sizes and digests.
A refusal creates no handoff and returns status 1.
Usage errors return 2; unexpected defects return 70 without internal diagnostics.
An existing handoff is never replaced.

Evidence documents are limited to 4 MiB each, verifier output to 1 MiB and artifacts to 512 MiB each.
JSON has a nesting limit of 512 and the shared limit of 4,300 integer digits.
The verifier has a 120-second deadline; each Go subprocess has a ten-minute deadline, and the MCP smoke has 30 seconds.
Links, special files, undeclared output files, missing subjects and ambiguous verifier results cause refusal.

## Release workflows

`.github/workflows/release-please.yml` starts on a push to `main`.
It maintains the release PR, binds the draft Release, and calls `.github/workflows/go-release.yml`.
That workflow runs only on `main`, and it calls canonical verification for the exact release commit.
It builds in a read-only job, signs in a separate attester, and admits with protected tooling and policy.
The candidate never executes with signing or publication authority.
`.github/workflows/go-publish.yml` publishes the admitted files.

The `install-go.sh` script installs the locked Go toolchain from the protected revision.
The build job installs the Bubblewrap package of the distribution and verifies that its namespaces work.
Local fixtures test verifier behavior; they do not prove a real signature or grant admission authority.

## Version and publication

`release-please-config.json` and `.release-please-manifest.json` hold the Release Please settings and the released version.
The manifest is empty until the first Go release.
`initial-version` selects 0.16.0 for that release.
`bootstrap-sha` starts its notes after the last Python release, 0.15.0.
The adapter `implementations/tooling/release-please/run.cjs` selects the commits by Git ancestry.
Subdirectory tags publish `github.com/OpenRAE/rae/implementations/go`; major versions above 1 require a separate module-path decision.

Release Please creates a draft bound to its exact source SHA and numeric Release ID.
`force-tag-creation` stays false: a Go module tag makes source available to module consumers.
The intake step selects that draft from the Release list, because GitHub finds only published Releases by tag.
The publisher creates that tag only after admission and successful asset readback.
It accepts an existing tag only when its fully dereferenced commit matches the admitted source.
A failed reference listing never establishes absence.

Only the checkout-free publisher has `contents: write`.
It downloads the admitted original bytes, rehashes all six files, checks the bound Release ID and reconciles every destination asset.
It never builds or executes downloaded artifacts.
Different retained bytes, changed tags, changed release identities and uncertain API responses stop publication.
It never overwrites an asset.

For recovery, rerun the failed publisher job in the original workflow run while its artifacts remain available.
Matching retained bytes discharge work already done; partial matching releases upload only missing files.
Do not rebuild to repair publication or substitute a new run's evidence for the original handoff.
After artifact expiry, stop and resolve the release identity and retention condition before another release attempt.

The runtime repository owns its composed `raes` executable and module.
Issue #1895 supplies that publisher and its exact SDL dependency.
This SDL workflow publishes no runtime artifact and transfers no files to that repository.
