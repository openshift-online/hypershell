# Data Model Transitional Specification

**ID prefix:** PLAT-DATT
**Status:** Transitional
**Amends:** `data-model.spec.md` (PLAT-DATA-38 Repository verification states, PLAT-DATA-41 Repository access, PLAT-DATA-44 Repository verification mode)

> **Transitional.** This file keeps two behaviors for each `Repository` that existed
> before `Repository` verification (PLAT-DATA-38). The migration gives it a challenge
> but no registrant, so a `platform:admin` can read its challenge and give it to the
> repository's maintainers. A duplicate registration from before the unique-URL rule
> keeps importing its other Kinds in the verification mode `observe`, as before. Registrations that are created after the migration always
> have a registrant, so this is not part of the desired end state. The grace import of
> these registrations is permanent behavior of the verification mode `enforce`
> (PLAT-DATA-44), because it applies to every registration that exists when an instance
> first runs in `enforce`.
>
> **Remove when:** on every instance, no non-deleted `Repository` has an empty
> `registrant` and empty `owners`.
>
> **Check:** on every instance, this command exits with status 0:
>
> ```shell
> curl -sf -H "Authorization: Bearer ${TOKEN}" "${HYPERSHELL_API_URL}/api/hypershell/ext/repositories?size=1000" \
>   | jq -e 'all(.items[]; ((.registrant // "") == "" and ((.owners // []) | length) == 0) | not)'
> ```
>
> The `TOKEN` is that of a `platform:admin`.
>
> **On removal:**
>
> 1. Delete this file and its `PLAT-DATT` row in `specs/ids.md`.
> 2. Add its IDs to the Retired IDs table in `specs/id-rename-map.md`.
> 3. Delete the `**Transitional:**` line in `data-model.spec.md` and the PLAT-DATT
>    references in PLAT-DATA-40 ("Identity capture") and PLAT-DATA-41 ("Challenge
>    visibility").
> 4. Delete the `platform:admin` challenge visibility for a registration with no
>    registrant, and the `legacy` import of a duplicate that is not the import holder,
>    in the API server. Delete the reference to PLAT-DATT-01 in PLAT-DATA-44.
> 5. Delete the signed-in user fallback of PLAT-DATA-45 ("Owners of the entry") and
>    the Hidden guidance kind for a missing username in
>    `hsctl-repository-verification.spec.md` (CLI-RVER-01) and
>    `web-console/repository-registrations.spec.md` (WEB-REPO-06), with their golden
>    cases in `tests/fixtures/registration-guidance/golden.json` and the code in
>    `hsctl` and the web console. Only a registration with no registrant needs them.
> 6. Run `make check`. It fails on every `Verifies:` marker that still names a
>    `PLAT-DATT` ID. Delete those test cases and the ID from each marker.

---

## Purpose

Before verification, a `Repository` had no registrant, no challenge, and no forge
identity. The migration that adds verification gives each existing registration the
verification fields of a new `Pending` registration, except the registrant. Without a
registrant and without owners, nobody could read its challenge, and its repository
could never verify it. This file lets a `platform:admin` read that challenge for a
limited time.

## Requirements

### Legacy compatibility: PLAT-DATT-01 -- Registrations Created Before Verification

The database migration that adds the verification fields of PLAT-DATA-38 SHALL set each
non-deleted `Repository` that exists at that time to:

- `verification_state` `Pending` and `verification_reason` `AwaitingProof`;
- a new `challenge` and `challenge_id`, as for a create (PLAT-DATA-38);
- `registrant` empty and `owners` empty;
- `forge_repository_id`, `forge_owner_id`, `forge_full_name`, and
  `forge_default_branch` empty. The first observation report that the API server
  accepts for it records the forge identity (PLAT-DATA-40, "Identity capture").

The migration SHALL change no other field, and SHALL NOT change the resources that the
registration imported. The import of such a registration then follows its
`import_source` (PLAT-DATA-44, "Import source"): as the import holder of its repository
it keeps importing in the mode `observe`, and in the mode `enforce` until its grace
period ends.

**Rolling upgrade.** While the migration runs, an API server from before it can still
serve and create a `Repository` that has none of the verification fields. The migration
SHALL give the new columns `verification_state` `Pending` and `verification_reason`
`AwaitingProof` as defaults, so such a registration is `Pending` at once. The API server
SHALL give each non-deleted `Repository` with no `challenge` its own new `challenge`, as
the migration does, within 10 minutes, in both verification modes. Such a registration
then follows the rules of a registration from before the migration. A control plane
that reads a `Repository` from an API server from before the migration gets no
`import_source`; the `RepositoryReconciler` SHALL then import that `Repository` as it
did before the migration. When `import_source` is set and `import_allowed` is `false`,
the `RepositoryReconciler` SHALL create, change, and prune nothing for that
`Repository` (`data-model.spec.md`, PLAT-DATA-38, "Import gating").

**Duplicates from before the unique-URL rule.** Records with the same normalized `url`
can exist from before the unique-URL rule of PLAT-DATA-10. Before verification each of
them imported every Kind except `PlatformServiceAccount`. In the mode `observe`, a
registration of this kind (empty `registrant` and empty `owners`) that is not the import
holder of its repository SHALL also have `import_source` `legacy` while it is `Pending`
or `Unverified` and no registration of its repository is `Verified`. The import SHALL
import no `PlatformServiceAccount` from it (`platform-service-accounts.spec.md`,
PLAT-PSA-27, refusal 5). In the mode `enforce` this rule does not apply.

**Challenge of a registration created before verification.** While a registration has
an empty `registrant` and empty `owners`, the REST representation SHALL also carry its
`challenge` for a `platform:admin`, so that an operator can give the repository's
maintainers the file content. The rollout verifies each existing registration itself:
its maintainers commit an entry with that challenge. A new registration of the same
repository would not own the resources that the existing registration imported, so it
is not the rollout path.

#### Scenario: PLAT-DATT-01.01 -- An existing registration becomes pending with a challenge

- GIVEN the `Repository` R1 for `https://github.com/openshift-online/hypershell` exists before the migration and imported the `Gateway` `gw-a`
- WHEN the migration runs
- THEN R1 SHALL be `Pending` with `verification_reason` `AwaitingProof`, a `challenge`, a `challenge_id`, an empty `registrant`, empty `owners`, and no forge identity
- AND `gw-a` SHALL be unchanged
- AND on an instance in the mode `observe`, R1 SHALL have `import_source` `legacy`

#### Scenario: PLAT-DATT-01.02 -- A platform:admin reads the challenge until the registration has owners

- GIVEN the `Pending` `Repository` R1 with an empty `registrant` and empty `owners`
- WHEN a `platform:admin` gets R1, and user-b, a `gateway:creator`, gets R1
- THEN the response to the `platform:admin` SHALL carry the `challenge` of R1
- AND user-b SHALL get `404 Not Found`, because R1 is visible only to a `platform:admin` (`data-model.spec.md`, PLAT-DATA-41, "Visible registrations")
- AND after a matching observation makes R1 `Verified` with `owners` `[maint-1]`, the response to the `platform:admin` SHALL NOT carry the `challenge` (PLAT-DATA-41)

#### Scenario: PLAT-DATT-01.03 -- A duplicate from before the unique-URL rule keeps its import in observe

- GIVEN an instance in the mode `observe`, and the `Pending` registrations R1 and R2 for `https://github.com/acme/app`, both from before the unique-URL rule, where R1 is the import holder
- WHEN the import runs
- THEN R1 and R2 SHALL each have `import_source` `legacy`, and each SHALL import its `Gateway` and `SandboxTemplate` declarations as before
- AND the import SHALL refuse each `PlatformServiceAccount` declaration of R2 with `repository_not_verified`
- AND on an instance in the mode `enforce`, R2 SHALL have `import_source` `none`

#### Scenario: PLAT-DATT-01.04 -- A registration created during the rolling upgrade gets a challenge

- GIVEN an instance in the mode `observe`, and the `Repository` R1 that an API server from before the migration created after the migration added the verification columns
- WHEN the API server runs its next background pass
- THEN R1 SHALL be `Pending` with `verification_reason` `AwaitingProof` and its own `challenge`
- AND R1 SHALL be the import holder of its repository with `import_source` `legacy`

#### Scenario: PLAT-DATT-01.05 -- The control plane follows the import gate of the API server

- GIVEN the `Repository` R1 that owns the imported `PlatformServiceAccount` `old-bot`, and whose `.hypershell` root declares only `fullsend-hosted`
- WHEN the `RepositoryReconciler` reads R1 with `import_source` `none` and `import_allowed` `false`
- THEN it SHALL create, change, prune, and disable no resource of R1, and SHALL report `fullsend-hosted` with `repository_not_verified`
- AND when it reads R1 with `import_source` `legacy` and `import_allowed` `true`, it SHALL create `fullsend-hosted`, prune `old-bot`, and remove the report
- AND when it reads R1 from an API server from before the migration, with no `import_source`, it SHALL import R1 as before the migration
