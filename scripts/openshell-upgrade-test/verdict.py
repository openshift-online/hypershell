#!/usr/bin/env python3
"""Verdict of the OpenShell upgrade qualification (CICD-UPQ-14, CICD-UPQ-15).

Usage: verdict.py <state dir> [checks.tsv]

Reads the saved results of a run and nothing else: results.tsv, run-meta.json
(written by `run.sh verdict` and `run.sh report`) and the required check set
(checks.tsv next to this file). Writes verdict.json into the state directory
and prints the overall verdict. Exit status: 0 for PASS, 1 for FAIL, 3 for
INCOMPLETE, 2 when the inputs cannot be read.

Rules:
  FAIL        any check of the scope recorded FAIL.
  INCOMPLETE  otherwise, a mandatory check of the scope is absent, SKIP, or
              has a PASS whose evidence does not match the required evidence;
              or the run is partial.
  PASS        otherwise.
The overall verdict is the worse of the upgrade and service exposure verdicts.
"""
import json
import os
import re
import sys

VERDICTS = ("PASS", "INCOMPLETE", "FAIL")  # in order of severity
EXIT = {"PASS": 0, "FAIL": 1, "INCOMPLETE": 3}
CANONICAL_PHASES = ["old", "legacy", "fixtures", "before", "pending", "upgrade", "after", "current", "reapply", "fresh",
                    "protocols", "signin", "lifecycle", "reconcile", "inactive", "supervisor"]
RESULT_FIELDS = ("verdict", "class", "id", "fixture", "phase", "name", "expected", "observed", "evidence")
CHECK_FIELDS = ("id", "scope", "class", "fixture", "phase", "evidence", "name", "expected")


def worst(*verdicts):
    return max(verdicts, key=VERDICTS.index)


def read_checks(path):
    checks = []
    with open(path, encoding="utf-8") as f:
        for n, line in enumerate(f, 1):
            line = line.rstrip("\n")
            if not line or line.startswith("#"):
                continue
            cols = line.split("\t")
            if len(cols) != len(CHECK_FIELDS):
                raise ValueError(f"{path}:{n}: expected {len(CHECK_FIELDS)} tab-separated fields, found {len(cols)}")
            check = dict(zip(CHECK_FIELDS, cols))
            if check["scope"] not in ("upgrade", "exposure"):
                raise ValueError(f"{path}:{n}: unknown scope {check['scope']!r}")
            if check["class"] not in ("mandatory", "optional", "qualification"):
                raise ValueError(f"{path}:{n}: unknown class {check['class']!r}")
            re.compile(check["evidence"])
            checks.append(check)
    ids = [c["id"] for c in checks]
    dup = sorted({i for i in ids if ids.count(i) > 1})
    if dup:
        raise ValueError(f"{path}: duplicate check ids: {', '.join(dup)}")
    return checks


def read_results(path):
    rows = []
    if not os.path.exists(path):
        return rows
    with open(path, encoding="utf-8", errors="replace") as f:
        for line in f:
            line = line.rstrip("\n")
            if not line:
                continue
            cols = line.split("\t")
            if len(cols) < len(RESULT_FIELDS):
                # A row this harness did not write in the current format
                # cannot prove anything; a FAIL in it still counts.
                rows.append({"verdict": "FAIL" if cols[0] == "FAIL" else "SKIP", "class": "unlisted",
                             "id": "", "fixture": "", "phase": cols[1] if len(cols) > 1 else "",
                             "name": line, "expected": "", "observed": "", "evidence": ""})
                continue
            rows.append(dict(zip(RESULT_FIELDS, cols[: len(RESULT_FIELDS)])))
    return rows


def read_json(path):
    try:
        with open(path, encoding="utf-8") as f:
            return json.load(f)
    except (OSError, ValueError):
        return {}


def completeness(meta):
    """The reasons the run is partial; empty for a complete run (CICD-UPQ-15)."""
    reasons = []
    build_id = meta.get("build_id") or ""
    phases = meta.get("phases") or []
    if not build_id:
        reasons.append("no build recorded")
    names = [p.get("phase") for p in phases]
    if names != CANONICAL_PHASES:
        reasons.append("phases recorded: " + (" ".join(names) or "none") + "; a complete run is one `run.sh all`: "
                       + " ".join(CANONICAL_PHASES))
    modes = {p.get("mode") for p in phases}
    if any(not str(m).startswith("all:") for m in modes) or len(modes) > 1:
        reasons.append("phases did not all run in one `run.sh all` (a phase ran alone or was run again)")
    builds = {p.get("build") for p in phases}
    if build_id and builds and builds != {build_id}:
        reasons.append("a phase ran against a different build")
    digests = meta.get("digests") or {}
    if not digests:
        reasons.append("candidate image digests not recorded")
    else:
        sets = [json.dumps(v, sort_keys=True) for v in digests.values()]
        if len(set(sets)) > 1:
            reasons.append("the candidate image digests changed during the run: " + ", ".join(sorted(digests)))
        for phase, d in digests.items():
            missing = [k for k in ("gateway", "controller", "api") if not (d or {}).get(k)]
            if missing:
                reasons.append(f"candidate digests recorded in {phase} lack: {', '.join(missing)}")
    if not meta.get("run_identity"):
        reasons.append("no run identity recorded")
    return reasons


def unverified_tls(meta):
    """The phases that did not verify TLS certificates (CICD-UPQ-09)."""
    return [p.get("phase") for p in meta.get("phases") or [] if p.get("tls") != "verified"]


def target_kind(meta):
    approved = set(meta.get("approved_clusters") or [])
    clusters = meta.get("fixture_clusters") or []
    # A run that accepted any certificate proves nothing about the edge
    # certificate, so it is diagnostic whatever the cluster.
    if unverified_tls(meta):
        return "diagnostic"
    if meta.get("driver") == "generic" and clusters and approved and set(clusters) <= approved:
        return "qualification"
    return "diagnostic"


def judge(checks, rows, meta):
    kind = target_kind(meta)
    partial = completeness(meta)
    by_id = {}
    for row in rows:
        by_id.setdefault(row["id"], []).append(row)
    known = {c["id"] for c in checks}
    scope_of = {c["id"]: c["scope"] for c in checks}

    class_of = {c["id"]: c["class"] for c in checks}
    failed = {"upgrade": [], "exposure": []}
    for row in rows:
        # On a diagnostic target the broker hop checks are information only
        # and change no verdict (CICD-UPQ-09); every other FAIL counts.
        if row["verdict"] == "FAIL" and not (kind == "diagnostic" and class_of.get(row["id"]) == "qualification"):
            failed[scope_of.get(row["id"], "upgrade")].append(row["id"] or row["name"])

    incomplete = {"upgrade": [], "exposure": []}
    for c in checks:
        mandatory = c["class"] == "mandatory" or (c["class"] == "qualification" and kind == "qualification")
        if not mandatory:
            continue
        got = by_id.get(c["id"], [])
        if not got:
            reason = "absent: the run recorded no result"
        elif any(r["verdict"] == "FAIL" for r in got):
            continue
        elif any(r["verdict"] != "PASS" for r in got):
            skip = next(r for r in got if r["verdict"] != "PASS")
            reason = f"{skip['verdict'].lower()}: {skip['observed'] or skip['evidence'] or 'no reason recorded'}"
        elif not all(r["evidence"] and re.search(c["evidence"], r["evidence"]) for r in got):
            reason = f"evidence missing: the PASS does not record evidence matching /{c['evidence']}/"
        else:
            continue
        incomplete[c["scope"]].append({"id": c["id"], "fixture": c["fixture"], "phase": c["phase"], "reason": reason})

    scopes = {}
    for scope in ("upgrade", "exposure"):
        if failed[scope]:
            scopes[scope] = "FAIL"
        elif incomplete[scope] or partial:
            scopes[scope] = "INCOMPLETE"
        else:
            scopes[scope] = "PASS"
    overall = worst(scopes["upgrade"], scopes["exposure"])
    counts = {v: sum(1 for r in rows if r["verdict"] == v) for v in ("PASS", "FAIL", "SKIP")}
    unlisted = sorted({r["id"] or r["name"] for r in rows if r["id"] not in known})
    return {
        "overall": overall,
        "upgrade": scopes["upgrade"],
        "exposure": scopes["exposure"],
        "complete": not partial,
        "partial_reasons": partial,
        "target_kind": kind,
        "unverified_tls_phases": unverified_tls(meta),
        "qualifies": overall == "PASS" and not partial and kind == "qualification",
        "failed": failed["upgrade"] + failed["exposure"],
        "incomplete": incomplete["upgrade"] + incomplete["exposure"],
        "unlisted_results": unlisted,
        "counts": counts,
        "required_checks": len(checks),
    }


def main(argv):
    if len(argv) < 2:
        print(__doc__, file=sys.stderr)
        return 2
    state = argv[1]
    checks_path = argv[2] if len(argv) > 2 else os.path.join(os.path.dirname(os.path.abspath(__file__)), "checks.tsv")
    try:
        checks = read_checks(checks_path)
    except (OSError, ValueError, re.error) as e:
        print(f"verdict: cannot read the required check set: {e}", file=sys.stderr)
        return 2
    rows = read_results(os.path.join(state, "results.tsv"))
    meta = read_json(os.path.join(state, "run-meta.json"))
    result = judge(checks, rows, meta)
    out = {
        "schema_version": 1,
        **{k: result[k] for k in ("overall", "upgrade", "exposure", "complete", "partial_reasons",
                                  "target_kind", "unverified_tls_phases", "qualifies")},
        "old_version": meta.get("old_version", ""),
        "candidate_version": meta.get("candidate_version", ""),
        "old_bundle": meta.get("old_bundle", ""),
        "candidate_bundle": meta.get("candidate_bundle", ""),
        "base_commit": meta.get("base_commit", ""),
        "head_commit": meta.get("head_commit", ""),
        "candidate_digests": next(iter((meta.get("digests") or {}).values()), {}),
        "driver": meta.get("driver", ""),
        "fixture_clusters": meta.get("fixture_clusters") or [],
        "run_identity": meta.get("run_identity", ""),
        **{k: result[k] for k in ("failed", "incomplete", "unlisted_results", "counts", "required_checks")},
    }
    try:
        with open(os.path.join(state, "verdict.json"), "w", encoding="utf-8") as f:
            json.dump(out, f, indent=2)
            f.write("\n")
    except OSError as e:
        print(f"verdict: cannot write verdict.json: {e}", file=sys.stderr)
        return 2
    print(f"verdict: {out['overall']} (upgrade {out['upgrade']}, service exposure {out['exposure']}; "
          f"{out['target_kind']} target, qualifies: {str(out['qualifies']).lower()})")
    for item in out["incomplete"][:20]:
        print(f"  incomplete  {item['id']}: {item['reason']}")
    if len(out["incomplete"]) > 20:
        print(f"  ... and {len(out['incomplete']) - 20} more in verdict.json")
    for reason in out["partial_reasons"]:
        print(f"  partial     {reason}")
    for failed in out["failed"]:
        print(f"  failed      {failed}")
    return EXIT[out["overall"]]


if __name__ == "__main__":
    sys.exit(main(sys.argv))
