# Research: Record Resolved Source Revision on SyntheticTestRun

All Technical Context unknowns are resolved below. Each entry: Decision, Rationale, Alternatives considered.

## R1. How the revision travels from a run to its SyntheticTestRun

**Decision**: Two channels, read by one pure resolver in the run reconciler, with a fixed precedence:

1. **Reported revision** (dynamic): an Argo output parameter named `source-revision` on any node of the Workflow. Used by fetchers that only learn the revision at fetch time (git branch → commit SHA, bucket prefix → manifest hash, OCI tag → digest). Wins if present and non-empty.
2. **Declared revision** (static): Workflow annotation `downlinklabs.io/source-revision`, written by `WorkflowBuilder` when the revision is known from the spec alone (inline content hash; later, an OCI ref already pinned by digest).

The source type always comes from the Workflow annotation `downlinklabs.io/source-type`, written by `WorkflowBuilder` for every source type.

**Rationale**: The run reconciler already reads the Workflow (for phase and the `playwright-report` artifact), so both channels sit on an object it already has. No new watches or RBAC are needed. Annotations on `CronWorkflow.spec.workflowMetadata` propagate to every spawned Workflow, and `BuildWorkflow` (used by the API trigger endpoint, ADR 0009) sets them directly, so scheduled and on-demand runs behave the same. Fetchers (#18–#20) only have to emit one output parameter. They never touch the reconciler, which satisfies spec FR-006.

**Alternatives considered**:
- *Read the revision from the SyntheticTest when the run completes*: violates FR-004, because an edit made mid-run would be recorded against a run that executed the old code.
- *Have the runner container compute and report the hash*: `spec.container.image` and `spec.container.command` are user-overridable, so the operator cannot rely on the runner cooperating. It also couples the inline path to the runner image version.
- *Write the revision onto the SyntheticTestRun from inside the pod*: needs the pod ServiceAccount to have write access on SyntheticTestRuns. That widens RBAC for user-controlled code and goes against Workflow Delegation (Principle II).

## R2. Making the inline revision match what actually ran

**Decision**: Use content-addressed, immutable inline-source ConfigMaps. The operator renders each inline source into a ConfigMap named `<test>-source-<h10>`, where `h10` is the first 10 hex characters of the SHA-256 of the inline string. The ConfigMap has `immutable: true` and the label `downlinklabs.io/synthetic-test=<test>`, and it is owned by the SyntheticTest. `WorkflowBuilder` derives the same name from the spec (a pure function) and mounts it.

**Rationale**: Today every run mounts the mutable `<test>-config` ConfigMap. A run submitted just before an edit can therefore mount the edited content, and the kubelet's ConfigMap cache can serve stale content to a new pod for up to the sync period. Either way, a revision declared at submit time could disagree with what ran. When the volume names the content-addressed ConfigMap, the mounted bytes and the declared revision are the same by construction, which satisfies FR-004 and SC-003. Immutable ConfigMaps are also not watched by the kubelet, which removes the cache-staleness window.

**Alternatives considered**:
- *Keep `<test>-config` and accept the race*: small window, but it breaks the guarantee the feature exists to provide ("same revision ⇒ same code").
- *Store the hash as an annotation on the mutable ConfigMap*: the pod still mounts whatever content is current, so this doesn't close the race.

## R3. Cleaning up old inline-source ConfigMaps

**Decision**: On each reconcile, the SyntheticTest reconciler keeps the current source ConfigMap plus the **two** most recent previous ones (ordered by creation timestamp) for that test, and deletes older ones. It also deletes the legacy `<test>-config` ConfigMap once the current source ConfigMap and CronWorkflow are in place. Owner references still garbage-collect everything when the SyntheticTest is deleted.

**Rationale**: A ConfigMap only has to exist between Workflow submission and pod creation. After that the volume is populated and deleting the ConfigMap does not affect the running pod. Keeping two previous versions covers a run that was submitted just before rapid successive edits. The approach needs no Workflow listing and no new RBAC.

**Alternatives considered**:
- *Delete a ConfigMap only when no non-completed Workflow references it*: exact, but it needs the SyntheticTest controller to list Workflows and to be re-triggered when Workflows complete. That adds more machinery than the risk justifies.
- *Never delete*: the number of ConfigMaps grows without bound with every edit.

## R4. API trigger runs after an edit

**Decision**: Accept a short delay. The API server builds an on-demand Workflow from the SyntheticTest it reads. If the operator hasn't yet created the new content-addressed ConfigMap, the pod waits in `ContainerCreating` until the next reconcile creates it, normally within a second.

**Rationale**: `WorkflowBuilder` must stay free of side effects (constitution, Single Responsibility). Creating ConfigMaps from the API server would duplicate operator ownership.

**Alternatives considered**: Have the API server create the ConfigMap. Rejected because it gives two writers to one operator-owned resource.

## R5. Inline revision format

**Decision**: `sha256:` followed by the 64-character lowercase hex SHA-256 of the exact UTF-8 bytes of `spec.source.inline`, with no normalization.

**Rationale**: Matches ADR 0011's example and the OCI digest format, so revisions look alike across source types. "No normalization" is required by the spec's edge case on whitespace.

## R6. When the revision is left empty (FR-003)

**Decision**: The resolver records the declared revision only if the Workflow has at least one node of type `Pod` (the test pod was created, so its source volume was mounted). A reported revision exists only if the fetch step emitted it. Otherwise `status.source.revision` is empty while `status.source.type` is still set.

**Rationale**: For inline, the content is placed when the kubelet mounts the volume, and mounting happens as part of creating the pod. A Workflow that fails before any pod exists (for example, rejected at admission or with an invalid spec) never placed content. For fetchers, an output parameter is only produced after a successful fetch.

## R7. Revision on probe metrics

**Decision**: Don't attach the revision to any metric, as a label or as an exemplar. The probe histogram is unchanged.

**Rationale**: The run record and API already answer "did the test change?". A `source_revision` label has unbounded cardinality. Exemplars avoid that, but they are sampled. They also need the operator's metrics endpoint to serve OpenMetrics (which means replacing controller-runtime's default handler), Prometheus started with `--enable-feature=exemplar-storage`, and exemplar support turned on in Grafana. That is a lot of operational surface for a hover shortcut. The issue only asks for metrics "where it makes sense".

**Alternatives considered**:
- *`source_revision` label*: unbounded cardinality.
- *`source_type` label*: bounded, but it changes the probe metric's label set and breaks existing queries.
- *Exemplars `{source_type, source_revision}`*: viable, and deferred. They can be added later without touching the run record or resolver.

## R8. Where the revision is surfaced

**Decision**: Only on the SyntheticTestRun CRD status and the API server's run responses. There is no Downlink UI yet, and the Grafana dashboard isn't changed.

**Rationale**: Grafana reads only from Prometheus. Showing the revision there would need a metric to carry it, which R7 rules out. The CRD plus the API is enough for now (decided with the user, 2026-12-14). A later feature can add a Grafana view, for example an info metric or a JSON data source pointed at the API, without changing the run record.
