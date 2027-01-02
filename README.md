# QDAS

## Approved 4D component migration

- The root `Info.plist` is authoritative at `21.0.0`; its `CFBundleShortVersionString` and `CFBundleVersion` must match `template.json` and `package.json`.
- Release archives use `<name>.4dbase/Contents/`, including `Contents/Info.plist`, `Contents/Resources/`, `Contents/Libraries/`, and `Contents/<name>.4DZ`. Source component folders retain their original project layout.
- **Build** is the only release dispatch. Its `mode` input defaults to `patch`; the integrated bump job reads the plist, commits and pushes synchronized source, and preflight/build/publication use the resulting SHA and prefix-free tag. `bump-version.yml` is retired. Earlier text describing a separate Bump workflow or an old package layout is superseded by this contract.


A 4D component that reads and writes **Q-DAS ASCII Transfer Format** files:
`.dfq`, or a `.dfd` / `.dfx` pair. It follows
[4d-component-template](https://github.com/miyako/4d-component-template): 4D
classes launch a bundled Go executable through `4D.SystemWorker` and exchange
versioned JSON with it. It is not a 4D plug-in. Day/month/year order, character
set (Shift_JIS included) and the meaning of empty positions are options.

> **Status: tested.** The Go CLI, source 4D host test and compiled component
> host test pass locally on macOS ARM64; see `AGENTS.md` for the full evidence
> matrix.

```4d
var $qdas : cs.QDAS.Transfer
var $target : Text
$target:="macOS-universal"
If (Is Windows)
  $target:="Windows-x64"
End if
$qdas:=cs.QDAS.Transfer.new($target)

$result:=$qdas.read(File("/DATA/shaft.dfq"))
If ($result.ok)
  $document:=$result.value.document
  $document.characteristics[0].measurements.push(New object("K0001"; 20.03; "dateTime"; "2026-12-30T09:15:00"))
  $result:=$qdas.write($document; File("/DATA/shaft-new.dfq"))
End if
If (Not($result.ok))
  ALERT($result.error.code+": "+$result.error.message)
End if
```

The document model, options, rules and error codes are in
[Transfer](component/QDAS/Documentation/Classes/Transfer.md). The generic process
layer is unchanged from the template:
[_CLI](component/QDAS/Documentation/Classes/_CLI.md),
[_Process](component/QDAS/Documentation/Classes/_Process.md).

## Layout

```
cli/                  Go, standard library only
  model.go            JSON document, K0xxx field table, number handling
  text.go             BOM and ANSI rules
  dates.go            K0004 orders and dateTime
  reader.go           K-fields, compact value lines, carry-over
  writer.go           validation, both layouts
  main.go             commands, limits, safe file output
component/QDAS/       4D component (namespace QDAS, class Transfer)
tests/                CLI contract, synthetic fixtures, 4D host smoke test
scripts/, tooling/    build, compile, package and release tooling from the template
```

## CLI contract

One JSON line per call, UTF-8, LF. Success goes to stdout; failure goes to
stderr with a nonzero status.

| Invocation | Success |
| --- | --- |
| `qdas-cli read --input a.dfq [--values a.dfx] [--encoding utf-8] [--date-order auto\|dmy\|mdy\|ymd] [--default-date-order dmy\|mdy\|ymd] [--empty-position carry\|clear] [--max-input-bytes n]` | document, encoding, diagnostics |
| `qdas-cli inspect --input a.dfq [--values a.dfx]` | same, without measurements |
| `qdas-cli write --document d.json --output b.dfq [--values b.dfx] [--layout lines] [--encoding utf-8] [--date-order …] [--default-date-order …] [--overwrite]` | what was written |
| `qdas-cli place --source f --output b.dfq [--values-source g --values b.dfx] [--overwrite]` | publishes files 4D has re-encoded |
| `qdas-cli capabilities` | encodings, layouts, known fields |
| `qdas-cli --version` | `{"protocol":1,"version":"21.0.2"}` |

## Build and test

```sh
python3 -m unittest discover -s tests -p test_cli.py -v
python3 scripts/accept_local.py --root . --repository miyako/QDAS \
  --tool4d /path/to/tool4d --cross
```

The second command needs a Mac. It builds all three Go targets, assembles the
universal binary, runs the smoke test from source, compiles and packages the
component, then runs the smoke test against the package. A local package is not
release ready. See [AGENTS.md](AGENTS.md) for the full playbook.
Regenerate fixtures with `python3 tests/make_fixtures.py`.

`workflow-contract.json` declares the CI profile, checked by
`scripts/workflow_contract.py` (needs `tooling/requirements-workflow.txt`). Publishing is optional and
separate; signed releases use the
[credential setup](AGENTS.md#user-owned-credential-setup-and-reuse) and
`scripts/set-release-secrets.sh`.

## Install after release

Add the GitHub dependency in the host's Dependency manager, or in
`Project/Sources/dependencies.json`:

```json
{
  "version": 2100,
  "dependencies": {
    "qdas": {"github": "miyako/QDAS", "tag": "21.0.2"}
  }
}
```

Tags are prefix-free: `0.1.0`, not `v0.1.0`. They do not follow 4D versions such
as `20.2.3` or `20R3.2`; see the
[Follow 4D version guide](https://blog.4d.com/follow-4d-version-a-smarter-way-to-manage-your-dependencies/).

## Format sources

* [Q-DAS ASCII Transfer Format](https://nexus.hexagon.com/community/public/q-das/w/data-format/12297/q-das-ascii-transfer-format) and its manual (2025)
* [Encoding](https://nexus.hexagon.com/community/public/q-das/w/data-format/14472/encoding)
* [Sequence of K-fields](https://nexus.hexagon.com/community/public/q-das/w/data-format/14473/sequence-of-k-fields-to-be-written)

Q-DAS is a trademark of its owner. This project is independent and its output has
not been certified by Q-DAS or Hexagon.
