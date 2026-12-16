# Vendored presentation manifest schema

`presentation-manifest-v0.json` is agent-action-capsule's
`schemas/presentation-manifest-v0.json` (the presentation contract,
`spec/presentation-contract-v0.md`), copied unmodified. capsulectl checks a
plugin's presentation manifests and wording packs against it
(`capsulectl/cli/plugin_presentations.go` in capsule-evidence). It is vendored because the pinned
aac Go module does not carry the repository's `schemas/` directory.

| | |
|---|---|
| source | agent-action-capsule main @ `81e804acee77dcba9754c8d846da4806d477db4e`, unchanged at `go/v0.11.0`, the tag `go.mod` pins (presentation contract revision 1, agent-action-capsule#215) |
| sha256 | `0dd26b529332eaefeffde39fd474da1707b46d686cb4199b771b45c37b18a6be` |

The digest is pinned again in `plugin_presentations_test.go`
(`TestThePresentationSchemaIsPinned`). Refresh the file and both digests
together, from the release `go.mod` pins, as a change of its own: a new schema
changes which plugin manifests are accepted.

## Built-in page manifests

`builtin/builtin-*.json` are capsule-viewer's
`go/presentation/builtin/builtin-*.json` at the release `go.mod` pins,
copied unmodified: the five page modules the page runtime
(capsule-viewer's `go/pageruntime`) registers by default. `capsulectl presentation build` checks the plugin
modules it puts in a page against them (presentation contract section 4.5),
after leaving out every module whose audiences exclude the page's.
Their digests are pinned in `presentation_build_test.go`
(`TestThePresentationRuntimeDeclarationIsTheRuntimes`), which also checks
that the runtime carries each id and declares the runtime
(`aac.presentation-api/v0`, version `0.1.0`) capsulectl checks modules
against. Refresh them with the runtime, from the release `go.mod` pins.

`presentationplugin/testdata/presentation-manifests/` holds the same directory's
example and negative manifests, as test vectors only.
