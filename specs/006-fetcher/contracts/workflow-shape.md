# Contract: Workflow shape for an external source

What `DefaultWorkflowBuilder.BuildCronWorkflow` / `BuildWorkflow` emit for a SyntheticTest with `spec.source.git` whose `status.source` is set. Golden-file unit tests check this. Inline output is unchanged byte for byte (SC-009).

## Input

```yaml
spec:
  entrypoint: run
  source:
    git: { url: https://github.com/downlinklabs/downlink.git, ref: main, path: examples/git-source }
status:
  source:
    revision: 3f2a9c1d5e8b7a6f4c3d2e1f0a9b8c7d6e5f4a3b
    url: http://downlink-fetcher.downlink.svc:8080/v1/artifacts/team-a/checkout-probe/3f2a9c1d….tar.gz?token=Qm9…
```

## Output (Workflow; the CronWorkflow carries the same under `workflowMetadata` / `workflowSpec`)

```yaml
metadata:
  labels: { downlinklabs.io/synthetic-test: checkout-probe }
  annotations:
    downlinklabs.io/source-type: git
    downlinklabs.io/source-revision: 3f2a9c1d5e8b7a6f4c3d2e1f0a9b8c7d6e5f4a3b
spec:
  serviceAccountName: <unchanged rule>
  entrypoint: run
  templates:
    - name: run
      inputs:
        artifacts:
          - name: tests
            path: /app/tests
            http:
              url: http://downlink-fetcher.downlink.svc:8080/v1/artifacts/team-a/checkout-probe/3f2a9c1d….tar.gz?token=Qm9…
      container:
        # defaults applied as today; no source volume mount
      outputs: { artifacts: [ playwright-report ] }   # only when artifactStorage.enabled, unchanged
  # no volumes for the source
```

## Invariants (each a unit test)

- **W1**: The `source-revision` annotation equals the revision in the artifact URL path.
- **W2**: No ConfigMap volume, no init container, and no `source-revision` output parameter for external sources.
- **W3**: Building the same SyntheticTest (spec and status) twice gives identical output.
- **W4**: A git SyntheticTest with an empty `status.source.url` returns `ErrSourceNotReady` from both build methods.
- **W5**: Inline output is unchanged (existing golden files untouched).
- **W6**: When `status.source` changes to a new revision, only the annotation and the URL change in the CronWorkflow.
