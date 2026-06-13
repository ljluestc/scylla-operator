**Description of your changes:**

This PR fixes a race in the generic resource apply flow where metadata inheritance can accidentally cross object lifetimes when an object is deleted and recreated with the same name.

`ApplyGenericWithHandlers` merges labels/annotations from the cached existing object into the required object before issuing `Update`. If the cache is stale and points to a previous object incarnation, inherited metadata can come from the wrong UID.

This change makes the update path carry a UID precondition by setting the update object's UID to the cached object's UID. That way, the API server rejects the update if the target name now points to a different object incarnation.

Key changes in this PR:

- In `pkg/resourceapply/helpers.go`:
  - keep existing resourceVersion handling,
  - set the update object's UID from the cached existing object before `Update`,
  - document why this prevents cross-lifetime metadata inheritance.
- In `pkg/resourceapply/core_test.go`:
  - add `TestApplyServiceSetsUIDPreconditionFromCachedObject`,
  - verify the outgoing update request includes the cached object's UID.

Why this change is needed:

- The apply flow currently inherits metadata from cache without verifying object lifetime identity.
- Name reuse after delete/recreate can cause stale metadata inheritance from a previous incarnation.
- UID precondition is the Kubernetes identity guard that prevents applying stale inheritance across incarnations.

Validation performed:

- `go test ./pkg/resourceapply -run 'TestApplyServiceSetsUIDPreconditionFromCachedObject|TestApplyService'`
- `go test ./pkg/resourceapply`

Risk assessment:

- Low risk, because this only tightens update identity checks in the generic apply path.
- In stale-cache scenarios, updates may fail fast and retry instead of mutating the wrong object incarnation.

**Which issue is resolved by this Pull Request:**
Resolves #2412
