# Data Model Transitional Specification

**ID prefix:** PLAT-DATT
**Status:** Transitional
**Amends:** `data-model.spec.md` (PLAT-DATA-38 Repository verification states, PLAT-DATA-42 CITrust requires a verified Repository)

> **Transitional.** This file keeps two behaviors for records that existed before
> `Repository` verification (PLAT-DATA-38) and the registered repository of a
> `CITrust` (PLAT-DATA-42): a 14-day grace import for each `Repository` registered
> before verification, and the link of each `CITrust` stored before the
> registered-repository rule when its repository verifies. They let existing
> registrations, such as `openshift-online/hypershell` on hyp0, keep importing while
> their repositories commit the registration file. They are not part of the desired end
> state.
>
> **Remove when:** on every instance, no non-deleted `Repository` has `legacy_grace`
> `true` in the state `Pending`, and no non-deleted `CITrust` has an empty
> `registered_repository_id`.
>
> **Check:** on every instance, both commands exit with status 0:
>
> ```shell
> curl -sf -H "Authorization: Bearer ${TOKEN}" "${HYPERSHELL_API_URL}/api/hypershell/ext/repositories?size=1000" \
>   | jq -e 'all(.items[]; (.legacy_grace and .verification_state == "Pending") | not)'
> curl -sf -H "Authorization: Bearer ${TOKEN}" "${HYPERSHELL_API_URL}/api/hypershell/ext/ci_trusts?size=1000" \
>   | jq -e 'all(.items[]; (.registered_repository_id // "") != "")'
> ```
>
> The `TOKEN` is that of a `platform:admin`, so that the `ci_trusts` list shows every
> trust.
>
> **On removal:**
>
> 1. Delete this file and its `PLAT-DATT` row in `specs/ids.md`.
> 2. Add its IDs to the Retired IDs table in `specs/id-rename-map.md`.
> 3. Delete the `**Transitional:**` line in `data-model.spec.md` and the PLAT-DATT
>    references in PLAT-DATA-10, PLAT-DATA-11, PLAT-DATA-38, PLAT-DATA-42, and
>    `control-plane.spec.md` CTRL-CORE-06.
> 4. Delete the `legacy_grace` field, the grace term of `import_allowed`, the
>    recording of forge identity from an observation report, and the link of trusts on
>    verification, in the API server and the control plane.
> 5. Run `make check`. It fails on every `Verifies:` marker that still names a
>    `PLAT-DATT` ID. Delete those test cases and the ID from each marker.

---

## Purpose

Before verification, any `gateway:creator` could register a `Repository`, and every
registered `Repository` was imported. Before the registered-repository rule, a `CITrust`
had no link to a `Repository`. The permanent rules (PLAT-DATA-38, PLAT-DATA-42) import
nothing from an unverified `Repository` and refuse a `CITrust` without a `Verified`
`Repository`. This file keeps the earlier behavior for those existing records for a
limited time, so that an existing deployment does not stop at the release.

## Requirements

### Legacy compatibility: PLAT-DATT-01 -- Grace Import for Registrations Created Before Verification

The database migration that adds the verification fields of PLAT-DATA-38 SHALL set each
non-deleted `Repository` that exists at that time to:

- `verification_state` `Pending` and `verification_reason` `AwaitingProof`;
- a new `challenge` and `challenge_id`, as for a create (PLAT-DATA-38);
- `pending_expires_at` 14 days after the migration;
- `registrant` empty and `owners` empty;
- `forge_repository_id`, `forge_owner_id`, `forge_full_name`, and
  `forge_default_branch` empty;
- the read-only field `legacy_grace` `true`. Every other `Repository` has
  `legacy_grace` `false`.

**Grace import.** For a `Repository` with `legacy_grace` `true`, `import_allowed` SHALL
also be `true` while all of these hold:

- `verification_state` is `Pending`;
- the time is before `pending_expires_at`;
- no observation report for it had `result` `NOT_FOUND` or `NOT_PUBLIC`;
- no other non-deleted `Repository` with `legacy_grace` `true` has the same
  normalized `url` (PLAT-DATA-10). A duplicate from before the unique-URL rule thus
  imports nothing until it verifies, so the self-trust check of PLAT-PSA-27 has one
  `Repository` for each repository. A registration created after the migration does
  not stop the grace import, because a `Pending` registration blocks nobody
  (PLAT-DATA-38).

During the grace import the `RepositoryReconciler` SHALL read the `import_path` subtree
at `default_branch`, as before verification, and the refusal 7 of
`platform-service-accounts.spec.md` PLAT-PSA-27 SHALL still apply. When the grace ends
without verification, the registration becomes `Expired` (PLAT-DATA-38) and its import
stops. The import SHALL NOT prune the resources that the grace import wrote.

**Challenge of a registration created before verification.** Such a registration has
no registrant and no owners. The REST representation SHALL also carry its `challenge`
for a `platform:admin`, so that an operator can give the repository's maintainers the
file content. The rollout verifies each existing registration itself: its maintainers
commit an entry with that challenge before `pending_expires_at`. A new registration of
the same repository would not own the resources that the existing registration
imported, so it is not the rollout path.

**Forge identity of a registration created before verification.** Such a registration
has no recorded forge identity. Until it has one, the control plane SHALL address its
repository by the path of its `url`. The first observation report with `result` `FOUND`
SHALL record `forge_repository_id` and `forge_owner_id` from the report (PLAT-DATA-40,
step 4 then compares with the recorded values). This is the only case where a report
sets them. The control plane SHALL send `result` `NOT_PUBLIC` when the forge does not
serve the repository to an anonymous reader.

#### Scenario: PLAT-DATT-01.01 -- An existing registration keeps importing for 14 days

- GIVEN the `Repository` R1 for `https://github.com/openshift-online/hypershell` exists before the migration
- WHEN the migration runs
- THEN R1 SHALL be `Pending` with `legacy_grace` `true`, a `challenge`, and `pending_expires_at` 14 days after the migration
- AND R1 SHALL have `import_allowed` `true`, and an import write for R1 SHALL be authorized
- AND a `platform:admin` who gets R1 SHALL see its `challenge`
- AND a `Pending` registration of the same URL that user-x creates after the migration SHALL NOT change the `import_allowed` of R1

#### Scenario: PLAT-DATT-01.02 -- The grace ends

- GIVEN the `Pending` `Repository` R1 with `legacy_grace` `true`
- WHEN `pending_expires_at` passes without a matching observation
- THEN R1 SHALL be `Expired` with `import_allowed` `false`
- AND the resources that R1 imported SHALL still exist

#### Scenario: PLAT-DATT-01.03 -- A private repository loses the grace

- GIVEN the `Pending` `Repository` R1 with `legacy_grace` `true` for a repository that is now private
- WHEN the control plane reports `result` `NOT_PUBLIC` for R1
- THEN R1 SHALL have `import_allowed` `false`

#### Scenario: PLAT-DATT-01.04 -- The first report records the forge identity

- GIVEN the `Pending` `Repository` R1 with `legacy_grace` `true` and no `forge_repository_id`
- WHEN the control plane reports `result` `FOUND` with `forge_repository_id` `123` and `forge_owner_id` `456`
- THEN R1 SHALL have `forge_repository_id` `123` and `forge_owner_id` `456`
- AND a later report with `forge_repository_id` `999` SHALL return `InvalidArgument`

### Legacy compatibility: PLAT-DATT-02 -- Link of CITrusts Stored Before the Registered-Repository Rule

A `CITrust` stored before PLAT-DATA-42 has an empty `registered_repository_id`. When a
`Repository` moves to `Verified` (PLAT-DATA-38), the API server SHALL, in the same
transaction, set `registered_repository_id` to that `Repository` for each non-deleted
`CITrust` that has an empty `registered_repository_id` and that the lookup of
PLAT-DATA-42 would find for that `Repository` (the same repository path, compared ASCII
case-insensitively, and the same provider). This is the backfill of those trusts. It
SHALL NOT change a trust whose `registered_repository_id` is set, also when it names a
deleted `Repository`. Until a trust is linked, it reports `repository_not_registered`
and the broker refuses it (PLAT-DATA-42).

#### Scenario: PLAT-DATT-02.01 -- An existing trust is linked when its repository verifies

- GIVEN a `CITrust` stored before PLAT-DATA-42 with `subject.repository` `acme/app` and no `registered_repository_id`
- AND the `Pending` `Repository` R1 for `https://github.com/acme/app`
- WHEN a matching observation makes R1 `Verified`
- THEN the trust SHALL have `registered_repository_id` R1 and `repository_registration` `verified`

#### Scenario: PLAT-DATT-02.02 -- A linked trust is not linked again

- GIVEN a `CITrust` whose `registered_repository_id` names the deleted `Repository` R0 for `acme/app`
- WHEN the `Repository` R2 for `acme/app` becomes `Verified`
- THEN the trust SHALL keep `registered_repository_id` R0 and report `repository_not_registered`
