# Quickstart results

**Run**: 2026-12-15 on the lab cluster (`the-grid`)
**Build**: operator, API and runner `sha-0da3480` (main, PR #24 squash-merged; its tree is identical to the PR head `b670eac`)
**Scratch namespace**: `downlink-quickstart`, created for the run and deleted afterwards

| Section | Result | Evidence |
|---------|--------|----------|
| §1 Automated checks | PASS | `make test`, `make lint` (operator) and `go test ./...`, `go vet ./...` (api) passed on the PR branch. |
| §2 Inline run records type and revision | PASS | Upgrade migration on the existing lab tests in `the-grid-synthetics`: each got a `<test>-source-<hash>` ConfigMap and its `<test>-config` was removed. `httbin-synthetic` runs up to 02:28:20Z (pre-rollout) have no `status.source`. Every run from 02:29:20Z on records `inline` / `sha256:2f53dbaa…`, which equals `shasum -a 256` of `spec.source.inline`. Scratch tests `qs-rev` and `qs-fail` revisions also match their inline hashes. |
| §3 Same code → same revision; edit → new revision | PASS | Five `qs-rev` runs before the edit all record `sha256:67098fd5…`. The first run after the edit (02:38:00) records `sha256:f094e3ba…`, matching the edited spec, and the CronWorkflow mounts `qs-rev-source-f094e3ba99`. All source ConfigMaps are `immutable: true`. No `-config` ConfigMap exists. After three more edits (five generations), only generations 5, 4 and 3 remain. |
| §4 Mid-run edit keeps the executed revision | PASS | `qs-slow-1797302220` (60 s test) started 02:37:00, and `spec.source.inline` was edited at 02:37:57. The run records `sha256:f3dc79b0…` (pre-edit) and mounted `qs-slow-source-f3dc79b0ff`, whose content is the `slow v1` test. The next run (02:38:00) records `sha256:ba0059c9…` and mounted `qs-slow-source-ba0059c936`. |
| §5 API server | PASS | `GET /runs/…` returns `sourceType`/`sourceRevision` equal to the CR status. A pre-upgrade lab run returns `null` for both with HTTP 200. `GET /tests/…/runs` for `httbin-synthetic` returns 10 runs without a revision (pre-upgrade) and 10 with one. |
| §6 Revision present vs. empty on failures | PASS | Scheduled `qs-fail` runs (test assertion fails) record their revision (FR-002). `qs-badimage` (non-existent image), terminated while in `ImagePullBackOff`, ends `Failed` with a Pod node and records `sha256:9ae7f588…`. A Workflow that failed before any pod existed (`qs-fail-a6194`, see below) records `type: inline` with no revision, and the API returns `sourceRevision: null` (FR-003). |

## Notes

- **Existing bug found, not caused by this feature**: `POST /trigger` builds on-demand Workflows with an empty `DefaultWorkflowBuilder{}` (`api/cmd/main.go:87`), so it has no runner image or Pushgateway URL. A triggered test that does not set `spec.container.image` fails at once with `invalid spec: templates.run.container.image may not be empty`. Scheduled runs are unaffected, because the operator passes `--runner-image`. That failed run (`qs-fail-a6194`) happened to provide the live evidence for the no-pod case in §6.
- **Quickstart corrections**: the list endpoint returns `{"runs": [...]}`, so §5 now uses `jq '.runs[]'`. For §6, Argo leaves an `ImagePullBackOff` pod running indefinitely, so the Workflow has to be terminated, and `spec.container.name` is required once `container` is set. Both are now in the quickstart.
