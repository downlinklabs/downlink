# Contract: Test Source Runtime Behaviour

Every source type, current and future, MUST meet this contract. It is copied into ADR `decisions/0011-synthetictest-source-union.md` as the normative text. Child issues #16–#20 implement against it.

## Obligations

1. **Place the tests.** Before the test step starts, the source writes the Playwright test files into the runner's test directory (today `/app/tests`). The source owns that directory's contents. Nothing else writes there.
2. **Report a revision.** The source produces one revision string that identifies exactly the content it placed. Running the same revision twice runs the same tests.

   | Source type | Revision |
   |-------------|----------|
   | `inline` | Content hash of the inline string (for example `sha256:<hex>`) |
   | `git` | Resolved commit SHA |
   | `bucket` | Object version/generation or ETag of the fetched content |
   | `oci` | Manifest digest (`sha256:<hex>`) |

   #16 decides how the revision gets onto `SyntheticTestRun.status`.
3. **Finish with a clear outcome.** The source either succeeds (tests placed, revision reported) or fails with an error from a classified set (for example not found, unauthorized, unreachable), which #17 defines. A failed fetch MUST NOT start the test step, and it MUST be distinguishable from a test failure.

## Non-obligations

- A source does not validate that the content is a valid Playwright suite. That shows up as a test failure.
- A source does not cache between runs unless its own fetcher chooses to.

## Credentials

A source needing credentials uses, in order: the pod's ServiceAccount (workload identity), then a referenced Secret in the SyntheticTest's namespace. Credential values never appear in the SyntheticTest.
