# API Representation and Collection Conventions

**ID prefix:** STD-API

**Status:** Active
**Applies to:** Every REST resource representation and collection that the api-server serves under `/api/hypershell/v1/` and `/api/hypershell/ext/`, and the gRPC messages that carry the same resources
**Related:** [`../ui/trust-performance.spec.md`](../ui/trust-performance.spec.md) (bounded client requests UIS-PERF-02), [`../../security/rbac-enforcement.spec.md`](../../security/rbac-enforcement.spec.md) (gateway read authorization and not-found masking SEC-RBAC-10), [`../../platform/data-model.spec.md`](../../platform/data-model.spec.md) (resource fields and API reference), [`../sdlc/kind-conformance.spec.md`](../sdlc/kind-conformance.spec.md) (shared list search path and conformance tests SDLC-CONF-13)

## Purpose

The size of an API response and the cost of producing it SHALL NOT grow with the
size of the fleet unless the client asks for more pages. This spec defines how an
API exposes a relationship that grows with the fleet, how its paginated
sub-collections behave, how the server computes the summaries that a client
shows, and which fields a client may search and sort an extension collection on.
A search or a sort on an extension collection SHALL NOT reveal a value that the
representation does not return. API designers apply these rules when they add or change a resource; the
web console applies the matching client rules in UIS-PERF-02.

## Requirements

### Requirement: STD-API-01 -- Fleet-Growing Relationships Are Paginated Sub-Collections

A server-populated field of a resource representation SHALL NOT be an array or a
map whose length grows with the number of fleet records (gateways, managed
clusters, sandboxes, users, members, findings, or similar records). The API SHALL
expose such a one-to-many relationship as a paginated sub-collection,
`GET <resource path>/{id}/<relationship>`, that follows STD-API-02. When a client
needs a summary of the relationship, the parent representation SHALL carry
server-computed counts or aggregates (STD-API-03) in its place.

A server-populated array MAY stay in a representation when its spec declares a
fixed maximum length that does not depend on the size of the fleet and the server
enforces that maximum (for example "at most the 100 most recent findings"). This
rule applies to the list response, the get response, and the gRPC messages that
carry the same resource, including watch events.

#### Scenario: STD-API-01.01 -- Representation size does not depend on the fleet size

- GIVEN a resource related to every gateway in the fleet
- WHEN a client reads it with 5 gateways and again with 500 gateways
- THEN both representations SHALL carry the same fields with no per-gateway array
- AND the per-gateway records SHALL be readable only through the resource's paginated sub-collection

#### Scenario: STD-API-01.02 -- A declared bounded array is allowed

- GIVEN a representation whose spec returns at most the 100 most recent related records
- WHEN 500 related records exist
- THEN the representation SHALL carry exactly 100 records
- AND the bound SHALL be stated in the spec that defines the representation

---

### Requirement: STD-API-02 -- Sub-Collection Pagination Contract

A paginated sub-collection SHALL accept these query parameters:

| Parameter | Accepted values | Required | Default |
|---|---|---|---|
| `page` | Integer, 1 or greater | No | `1` |
| `size` | Integer from 1 to 100 | No | `20` |
| `orderBy` | Comma-separated `<field> asc` or `<field> desc` terms over the fields the sub-collection declares as sortable | No | The order the sub-collection declares |
| `search` | The search language of the other collection endpoints, over the fields the sub-collection declares as searchable | No | No filter |

A sub-collection MAY also declare filter parameters of its own (for example
`outcome`), each with its accepted values. The server SHALL reject a `page`,
`size`, `orderBy`, `search`, or declared filter value outside these rules, or one that names an undeclared field, with `400` and a message that
names the parameter. The response SHALL carry `kind`, `page`, `size` (the number of
items returned), `total` (the number of items that match the request), and
`items`. The order SHALL be stable: the server SHALL append the record identifier
as the last sort key.

When a row shows display data from a related record (for example a gateway name),
the server SHALL join that data in the same query. The server SHALL apply the
caller's read authorization for the related record row by row: when the caller
may not read the related record, the server SHALL omit the joined field from that
row and SHALL still return the row. A search on a joined field SHALL match only
rows whose joined field the caller may read. A sort on a joined field SHALL place
rows whose joined field is omitted after all other rows, ordered by record
identifier, so their position reveals nothing about the omitted value.

#### Scenario: STD-API-02.01 -- Page size outside 1 to 100 is rejected

- GIVEN a paginated sub-collection
- WHEN a client requests `size=101` or `size=0`
- THEN the server SHALL respond `400` and name the `size` parameter
- AND a request without `size` SHALL return at most 20 items with `total` set to the number of matching items

#### Scenario: STD-API-02.02 -- Joined display data respects the caller's read authority

- GIVEN a sub-collection row whose related gateway the caller may not read
- WHEN the caller lists the sub-collection
- THEN the row SHALL be returned without the joined gateway name and the request SHALL succeed
- AND a search for that gateway's name SHALL NOT match the row

---

### Requirement: STD-API-03 -- Server-Computed Summaries Over Live Records

When a representation reports a count, total, or other summary over related
records, the server SHALL compute it in the data store (for example with
`COUNT ... GROUP BY`) and SHALL count only live related records. A soft-deleted or
otherwise deleted record SHALL NOT contribute to a summary, and a summary SHALL
agree with the `total` of the matching sub-collection request.

#### Scenario: STD-API-03.01 -- A deleted related record leaves the summary

- GIVEN a resource whose summary counts 13 related gateways
- WHEN one of the gateways is deleted
- THEN the next read of the summary SHALL count 12
- AND the related sub-collection SHALL report `total` 12

---

### Requirement: STD-API-04 -- Extension Collection Search and Sort Accept Only Representation Fields

On an extension Kind collection list, `GET /api/hypershell/ext/<kinds>`, the
server SHALL accept a field in the `search` filter or in an `orderBy` term only
when the field is a searchable field of the Kind. The searchable fields of a Kind
are the columns of its table whose value the Kind's public REST representation
returns, as a top-level field or as a nested field. For example, `CITrust` returns
the `subject_repository` column as `subject.repository`, so `subject_repository`
is a searchable field of `CITrust`. A client names a searchable field by its
column name. A Kind MAY declare a smaller set of searchable fields in its spec.

Every other identifier is not searchable. This includes a column that the
representation does not return (for example `deleted_at`, stored trace context,
or a stored secret, challenge, or internal identifier) and a name that is not a
column. A new column becomes searchable only when the representation returns its
value. The server SHALL apply this rule to:

- every identifier in every operand position of the `search` filter;
- a bare identifier (`name`) and the column part of a qualified identifier
  (`table.column`). The table part of a qualified identifier SHALL be the listed
  Kind's own table name in lower case, and its column part SHALL be a searchable
  field of that Kind. An identifier qualified by another table, or by the table
  name in another case, is not searchable. Any other identifier form, such as a
  quoted identifier, a JSON path, or a database-qualified name, is not
  searchable;
- the field of every `orderBy` term.

The server SHALL compare field names case-insensitively, so `NAME` and `name`
name the same field and `STATUS_MESSAGE` is not searchable when `status_message`
is not.

When a request names a field that is not searchable, the server SHALL respond
`400` before it runs a query. The message SHALL name the field and the parameter
(`search` or `orderBy`). The response for a column that the representation does
not return SHALL have the same status and message form as the response for a name
that is not a column, so a client cannot learn which hidden columns exist.

The server SHALL apply this check on the shared list path for every `ext` Kind
(SDLC-CONF-13), so a new `ext` Kind gets it with no per-Kind code. A paginated
sub-collection uses the fields it declares (STD-API-02). A core `/v1` Kind list
keeps the unknown-column check of SDLC-CONF-13.

#### Scenario: STD-API-04.01 -- A column that the representation does not return is refused in search

- GIVEN an `ext` Kind with a column that its representation does not return (for
  example the stored `status_message` column of `AgentRuntime`)
- WHEN a client lists `GET /api/hypershell/ext/agent_runtimes?search=status_message like '%x%'`
- THEN the server SHALL respond `400` with a message that names `status_message`
- AND the server SHALL NOT run a query
- AND the response SHALL have the same status and message form as the response
  to `search=no_such_column like '%x%'`

#### Scenario: STD-API-04.02 -- An upper-case name is compared case-insensitively

- GIVEN the `AgentRuntime` Kind and an `AgentRuntime` named `r1`
- WHEN a client lists it with `search=STATUS_MESSAGE like '%x%'`
- THEN the server SHALL respond `400` with a message that names `STATUS_MESSAGE`
- AND a list with `search=NAME = 'r1'` SHALL respond `200` with the same items as
  `search=name = 'r1'`

#### Scenario: STD-API-04.03 -- The column part of a qualified identifier is checked

- GIVEN the `AgentRuntime` Kind
- WHEN a client lists it with `search=agent_runtimes.status_message like '%x%'`
  or with `search=AGENT_RUNTIMES.STATUS_MESSAGE like '%x%'`
- THEN the server SHALL respond `400` with a message that names the field
- AND the server SHALL NOT run a query
- AND a qualified identifier whose column part is a searchable field of the named
  table's Kind, for example `agent_runtimes.name`, SHALL pass this check
- AND an identifier qualified by another table, for example `gateways.name`,
  SHALL be refused with the same `400` form

#### Scenario: STD-API-04.04 -- orderBy accepts only searchable fields

- GIVEN the `AgentRuntime` Kind
- WHEN a client lists it with `orderBy=status_message asc` or with
  `orderBy=STATUS_MESSAGE desc`
- THEN the server SHALL respond `400` with a message that names the field and
  the `orderBy` parameter
- AND a list with `orderBy=name asc` SHALL respond `200` with the items ordered
  by `name`

#### Scenario: STD-API-04.05 -- A column returned as a nested field is searchable

- GIVEN a `CITrust` whose representation returns `subject.repository` as `org/repo`
- WHEN a client lists `GET /api/hypershell/ext/ci_trusts?search=subject_repository = 'org/repo'`
- THEN the server SHALL respond `200` and the items SHALL include that `CITrust`

#### Scenario: STD-API-04.06 -- The searches that clients send today stay accepted

- GIVEN the find-by-name search `name = '<name>'` that `hsctl apply` sends for
  every `ext` Kind (SDLC-CONF-13.04), and the `orderBy=name asc` that the web
  console sends for platform gateway policies
- WHEN each request reaches the server
- THEN each SHALL respond `200`
