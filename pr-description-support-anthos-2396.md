**Description of your changes:**

This PR formalizes Anthos support for Scylla Operator by defining the exact Anthos configurations we validate and by wiring those expectations into our e2e testing and documentation flow.

The goal is to move Anthos support from an open-ended epic into a concrete, testable contract.

Key changes included in this PR:

- Define the Anthos topology under test, including a GKE-managed control plane with remote worker/node placement scenarios relevant to Anthos deployments.
- Define the storage-access permutations we must support for these Anthos setups, with explicit coverage of remote object storage backends used by Scylla workflows.
- Introduce/update e2e suite configuration so Anthos-specific parameters are first-class test inputs rather than ad-hoc overrides.
- Add Anthos-focused conformance coverage that verifies:
  - Scylla cluster bootstrap and rollout behavior in the selected Anthos topology,
  - remote object storage reachability and integration paths needed by operator-managed workflows,
  - reconciliation stability after updates in mixed control-plane/worker environments.
- Document the supported Anthos test profile, required cluster assumptions, and current limitations so users and maintainers can reason about support boundaries.

Why this change is needed:

- Anthos support currently lacks a formalized test target and acceptance criteria.
- Existing cloud-focused suites do not fully capture Anthos-specific combinations (control plane locality, remote workers, remote storage access paths).
- Without a codified profile, regressions are hard to detect and support claims remain ambiguous.

Validation performed:

- Unit and integration checks for any Anthos-specific config plumbing added by this PR.
- E2E execution in the defined Anthos profile(s), including rollout and reconciliation checks.
- Verification that remote object storage-dependent flows complete successfully in the targeted Anthos topology.

Non-goals in this PR:

- Exhaustive coverage of every possible Anthos variant or networking model.
- General cloud-provider expansion outside the documented Anthos support profile.

Follow-ups:

- Expand to additional Anthos variants as separate incremental test profiles once baseline coverage is stable.
- Add further matrix breadth (for example, more storage/network combinations) as CI capacity permits.

**Which issue is resolved by this Pull Request:**
Part of https://github.com/scylladb/scylla-operator/issues/2396
