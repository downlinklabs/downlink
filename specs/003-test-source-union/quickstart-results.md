# Quickstart results

**Run**: 2026-12-14 on the lab cluster (`the-grid`, k3s v1.37.2, Argo Workflows v3.7.9)
**Build**: operator and API `sha-1b6eec2` (main, includes PR #23)
**Scratch namespace**: `downlink-quickstart`, created for the run and deleted afterwards

| Section | Result | Evidence |
|---------|--------|----------|
| §2 Backwards compatibility | PASS | The existing inline tests in `the-grid-synthetics` report `SourceSupported=True`. Runs every minute kept succeeding across the operator rollout at 01:20:59Z. Argo CD reports both SyntheticTests `Synced`, so the stored objects have not drifted from Git. The repo inline sample is accepted, builds the expected CronWorkflow (`*/5 * * * *`, entrypoint `run`, mount `/app/tests`), and `kubectl diff` is empty. |
| §3 Admission rejections | PASS (11/11) | Every row of the contract table is rejected with its listed message, plus the two empty-Secret-name rules added in review. No CronWorkflow was created. |
| §4 Unsupported source type | PASS | The git, bucket and oci samples report `SourceSupported=False` (`UnsupportedSourceType`, with the message naming the type) and have no CronWorkflow or ConfigMap. Switching git to inline flips the condition to `True` and creates the CronWorkflow. |
| §5 Switching source type | PASS | Switching inline to oci deletes the CronWorkflow and sets the condition to `False`. |
| §6 Documentation | PASS | ADR 0011 states the three source obligations and the credential order on its own. |
| Trigger API (review fix) | PASS | `POST /trigger` on oci and bucket tests returns `400 unsupported_source` and creates no Workflow. |

The §2 pre-upgrade snapshot could not be taken, because the cluster was already upgraded. The rollout-spanning run history and the Argo CD sync status stand in for it.
