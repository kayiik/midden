# Local distribution preparation

This tooling prepares and checks local products. Public package submission,
publishing, tags, main merges and remote CI dispatch are separate actions.

## Signing hooks

`build-release.py` can sign **Midden's own Core and App binaries** before
their hashes/archives are created. The pinned third-party kernel remains
unchanged. Signing is opt-in:

```text
python -B scripts/build-release.py --out NEW_PRODUCTS --targets windows/amd64 --signing-profile PROFILE.json --signing-evidence NEW_EXTERNAL_LOGS
```

The external profile has schema `midden.signing/v1`, a `targets` object and
an entry for every requested target:

```json
{
  "schema": "midden.signing/v1",
  "targets": {
    "windows/amd64": {
      "identity": "EXPECTED_CERTIFICATE_THUMBPRINT",
      "sign": ["LOCAL_SIGNER_EXECUTABLE", "{file}"]
    }
  }
}
```

The operator chooses the actual signer arguments and identity; reference key
material through the signing tool's normal credential store/environment, not
literal passwords in committed profiles. Commands run as argv, with closed
stdin, file logs, owned descendant cleanup and a 120-second deadline.

After signing, Windows uses native `Get-AuthenticodeSignature`, requiring
`Valid` and the expected certificate thumbprint. macOS uses `codesign --verify
--strict` and checks the expected team identifier. Notarisation is not inferred.
Native verification needs the matching OS; cross-compilation and a contract
double cannot establish an actual trusted signature. Missing identities or
machines remain blockers for a signed-artifact claim. Default builds remain
unsigned; the build manifest records signature checks only when performed.

## Package definitions

After the ordinary release verifier has checked the reviewed products:

```text
python -B scripts/package_managers.py --directory VERIFIED_PRODUCTS --out NEW_PACKAGE_DEFINITIONS
```

This checks actual Core archive hashes and creates local winget portable-ZIP,
Scoop and Homebrew definitions plus `package-plan.json`. Definitions use the
actual release version/target URLs/hashes, not placeholder checksums. Select
`--managers` for a subset; the default needs all six Core targets. `--base-url`
accepts a credential-free HTTPS directory for a chosen staging endpoint.

These definitions package **Core**. Bundle and App retain their independently
tested installer modes and user-data/modified-file rules. Definition generation
does not install or submit a package. Native manager validation and actual
install/upgrade/removal require the corresponding manager and reviewed local
products; synthetic schema contracts are separate evidence.

## Final local stages

`check-local.py` distinguishes focused checks and native `suites` from the full
installer/host/platform `matrix`, packaged `e2e` and explicit `live` stages.
`full` includes every stage. Independent checks use bounded process workers;
packaging/live/E2E dependencies keep their order. Required missing evidence
stays blocked. Linux checks use an
owned Docker image/container, read-only source mount, isolated profile and
the pinned Linux kernel. Dependency/image preparation can download; test
execution disables container networking.

Final product/E2E drivers build all six targets from a **clean committed**
revision, or consume `--release VERIFIED_PRODUCTS`. They do not manufacture a
commit. Installer checks exercise independent modes in throwaway profiles;
native execution is distinct from cross-compilation. Four-host configuration
checks do not substitute for actual skill/model/content journeys.

## Explicit live profile and human review

`check-local.py live --profile PROFILE.json --out NEW_REPORT` (or `full
--live-profile PROFILE.json`) executes only explicitly selected commands.
Profile schema is `midden.live-profile/v1` with `max_wall_seconds` (1..3600)
and 1..80 cases. A case specifies `mode` (`bundle`/`app`), `host`, `model`,
`outcome`, bounded `argv`, `timeout_seconds`, and nonempty relative
`expected_artifacts` for file deliveries. `{work}` expands to that case's delivery directory.
Optional `environment_files` maps credential variable names to existing
small local files read into process memory; `credential_home` deliberately
references an existing host profile. Credentials are not copied into scratch
profiles or printed by the driver. Host-specific call/spend limits belong in
the selected CLI's actual argv; the driver enforces case/wall-time bounds.

The host adapter must also retain `run-result.json` (`midden.host-run/v1`):
completed real generation, actual model/host, skill read and tool-call trace.
Exit status and artifact existence/hashes alone remain insufficient. Keep
independent quote/receipt/share-safe checks, decoder/render evidence and
provider refusals. A refusal is error-path evidence, not successful creation.
The reported host and model must match the selected case.

Live coverage is by journey, not the product of every skill and host.
The trace's `outcome` must match the case to earn coverage:

- For `mode: "bundle"`, exercise `investigation`, `article`, `short-form`,
  `report`, `teaching`, `lessons`, `presentation`, `long-form`, `media` and
  `multi-output` on `host: "copilot"`. Record `access: "cli"`, actual
  `midden` operations in `tool_calls` (command names such as `midden read`
  or `midden collection verify`, without private arguments), and passing
  `checks.mcp_disabled` and `checks.core_cli`. Verify a successful evidence
  operation, not a version check, help text or a call through MCP.
  The other hosts' configuration checks remain separate.
- For `mode: "app"` use `host: "app"` and `access: "ui"`. A free, keyless
  answer-only investigation and a saved, reopened revision of a creative
  output must each record `provider_source: "free"` and
  `checks.free_setup: "pass"`. The latter also needs `checks.revision: "pass"`.
  Check the visible provider and interactions, not just the connection test.
- For `questions`, `stop` and `late-reply`, an App case may specify
  `delivery: "interaction"` without files. Record the passing outcome by
  name in `checks` and `no_unrequested_files: "pass"`. The completed
  exercise must demonstrate the requested control actually worked.

For release qualification pass `--release DIRECTORY` to `live`. `full`
passes the reviewed product directory to the live driver automatically.
Without it a live profile can still run diagnostically but cannot qualify
an installed build. Each host trace must include the actual `target`
(for example `windows/amd64`) and `product_files`, a map of installed
relative paths to lowercase SHA-256 hashes measured from the files in use.
Include the Core executable and all bundle files under `skills/`; for
App cases also include `midden-ui` and `app/compa-kernel`. Use `/` separators
and include `.exe` on Windows executables. Do not copy expected hashes from
the manifest. The live driver checks the measurements against `manifest.tsv`;
E2E requires that same manifest, even for a rebuild of the same commit.

An `investigation` case may instead set `delivery: "answer"` and omit
`expected_artifacts`. Its evaluator trace retains the nonempty `answer`,
the supporting `record_ids`, skill and tool use, and passing `citations`,
`share_safe` and `no_unrequested_files` checks. Keep the trace separate
from the person's workspace. This does not count as a file or media case.
Review fingerprints include the source commit, not just a diff that would
be empty on every clean checkout.

All requested outcomes and a person's quality review remain required. The
profile can reference `human_review`: a `midden.human-review/v1` JSON document
with reviewer, source fingerprint and accepted faithfulness, usefulness,
voice, teaching, media and skill-generalisation checks. Human judgement is
labelled as such; it is never inferred from structural tests.
