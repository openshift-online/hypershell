#!/usr/bin/env python3
"""Render the upgrade test's PR comment (Markdown) and HTML report.

Usage: render.py <state dir>

Reads only files `run.sh report` saved in the state directory, so it works
after cleanup and on a machine that never saw the cluster:

  facts.json     versions, bundles, images, environment, run link
  results.tsv    one check per line: verdict, phase, name, evidence
  probe.log      the client probes during the rollout
  config.diff    `diff` of the main gateway's gateway.toml, before and after
  db.diff        `diff` of its tables and migrations, before and after
  sandboxes.txt  sandboxes that ran through the upgrade: name, image

Writes comment.md and report.html next to them. The HTML has no scripts and
loads nothing from the network, so it renders offline and in sandboxed viewers.
"""
import html
import json
import re
import sys
from pathlib import Path

MARKER = "<!-- openshell-upgrade-test -->"

STEPS = [
    ("before", "Start on the old version",
     "Two gateways, sandboxes, a stored credential and an egress policy, all on the old version."),
    ("pending", "Ask too early",
     "The new bundle is requested while only the old controller runs. Nothing may move, and the gateway must say why."),
    ("upgrade", "Roll the new controller in",
     "The waiting gateway must upgrade by itself while a client keeps asking for its status."),
    ("after", "Check what survived",
     "Sandboxes, data, secrets, database, the stored credential, egress and the old CLI."),
    ("current", "Upgrade with current",
     "target_bundle=current moves the idle gateway to this controller's bundle."),
    ("reapply", "Force a reapply",
     "A #token makes Helm run again; the gateway pod must stay."),
    ("fresh", "Install from scratch",
     "A new gateway, provider and sandbox on the new version: credential, supervisor and egress."),
]


def read(d, name, default=""):
    p = d / name
    return p.read_text() if p.exists() else default


def load(d):
    facts = json.loads(read(d, "facts.json", "{}"))
    rows = [l.split("\t") for l in read(d, "results.tsv").splitlines() if l.strip()]
    rows = [(r + ["", "", "", ""])[:4] for r in rows]
    probes, offset, prev = [], 0, None
    for line in read(d, "probe.log").splitlines():
        t, _, rest = line.partition("  ")
        if not re.fullmatch(r"\d\d:\d\d:\d\d", t):
            continue
        h, m, s = map(int, t.split(":"))
        sec = h * 3600 + m * 60 + s + offset
        if prev is not None and sec < prev:  # the log crossed midnight
            offset += 86400
            sec += 86400
        prev = sec
        ver = rest.split("Version: ")[1].strip() if "Version: " in rest else ""
        probes.append((sec, t, "Connected" in rest, ver))
    return facts, rows, probes


def diff_lines(text):
    """The +/- lines of a normal `diff` output, as (sign, text)."""
    out = []
    for line in text.splitlines():
        if line.startswith("< "):
            out.append(("-", line[2:]))
        elif line.startswith("> "):
            out.append(("+", line[2:]))
    return out


def review_points(facts, rows, config, db, sandboxes):
    """What a reviewer must judge, in plain sentences, most important first."""
    pts = []
    if any(r[0] == "SKIP" and "sandbox service" in r[2] for r in rows):
        pts.append(("warn", "**Sandbox service exposure was skipped.** Managed application ingress is not configured for this upgrade test; service continuity was not verified."))
    for r in rows:
        if r[0] == "FAIL":
            pts.append(("fail", f"**Failed: {r[2]}.** Evidence: `{r[3]}`."))
    migrations = [t for s, t in db if s == "+" and " cols=" not in t and not t.startswith("#")]
    if migrations:
        pts.append(("warn", "**New database migration"
                    + ("s" if len(migrations) > 1 else "") + "**: "
                    + ", ".join(f"`{m}`" for m in migrations)
                    + ". It is one-way: going back needs a database restore."))
    lost = [t for s, t in db if s == "-"]
    if lost:
        pts.append(("fail", "**Tables or migrations disappeared**: " + ", ".join(f"`{t}`" for t in lost) + "."))
    settings = [t for s, t in config if s == "+" and not re.match(r"\w*image\s*=", t)]
    if settings:
        pts.append(("warn", "**Gateway settings added or changed**: " + ", ".join(f"`{t}`" for t in settings)
                    + ". Each should be explained by this change or the upstream release notes."))
    removed = [t for s, t in config if s == "-" and not re.match(r"\w*image\s*=", t)
               and not any(t.split("=")[0].strip() == a.split("=")[0].strip() for a in settings)]
    if removed:
        pts.append(("warn", "**Gateway settings removed**: " + ", ".join(f"`{t}`" for t in removed) + "."))
    k = re.match(r"(\d+)\.(\d+)", facts.get("kernel") or "")
    if k and (int(k.group(1)), int(k.group(2))) >= (6, 4):
        pts.append(("info", f"**Egress was tested on kernel {facts['kernel']} only.** It says nothing about "
                    "RHEL 9 or RHCOS nodes (kernel 5.14), where OpenShell v0.1.10 broke egress."))
    # Each running sandbox has a supervisor pod next to it; count those.
    running = sum("supervisor" in img for _, img in sandboxes) or len(sandboxes)
    if running:
        pts.append(("info", f"**{running} running sandbox{'es' if running > 1 else ''} keep the "
                    f"{facts.get('old_tag') or 'old'} supervisor** until they restart. This is expected."))
    return pts


def step_summary(key, rows):
    ev = {r[2]: r[3] for r in rows if r[1] == key}
    if key == "upgrade":
        took = next((v for k, v in ev.items() if k.startswith("main gateway upgraded")), "")
        gap = next((v for k, v in ev.items() if k.startswith("clients were cut off")), "")
        bits = []
        if took:
            bits.append(f"the waiting gateway upgraded {took}")
        m = re.search(r"longest gap (\d+)s", gap)
        if m:
            bits.append(f"clients were cut off for {m.group(1)} s at most")
        return "; ".join(bits)
    if key == "current":
        v = next(iter(ev.values()), "")
        return f"the idle gateway upgraded in {v}" if v else ""
    if key == "fresh":
        v = next((v for k, v in ev.items() if k.startswith("new gateway comes up")), "")
        return f"the new gateway was Running in {v}" if v else ""
    return ""


def markdown(facts, rows, config, db, sandboxes):
    passed = sum(r[0] == "PASS" for r in rows)
    failed = sum(r[0] == "FAIL" for r in rows)
    old, new = facts.get("old_tag") or "old version", facts.get("new_tag") or "new version"
    out = [MARKER, f"## OpenShell upgrade test: {old} to {new}", ""]
    if not rows:
        out.append("**No checks ran.** The test stopped before its first check; see the job log.")
    elif failed:
        out.append(f"**Failed: {failed} of {len(rows)} checks.** See the points below and the full report.")
    else:
        out.append(f"**Passed: {passed} of {len(rows)} checks.** Existing gateways moved to the new version "
                   "without losing sandboxes, credentials, data or egress"
                   + (", and a new gateway works on it." if any(r[1] == "fresh" for r in rows) else "."))
    out += ["", "| What | Value |", "|---|---|",
            f"| Environment | {facts.get('environment', '-')} |",
            f"| Old stack | `{old}`, bundle `{facts.get('old_bundle', '-')}` |",
            f"| New stack | `{new}`, bundle `{facts.get('new_bundle', '-')}` |"]
    if facts.get("kernel"):
        out.append(f"| Sandbox kernel | `{facts['kernel']}` |")
    if facts.get("report_url"):
        out.append(f"| HTML report | [open it, then select Preview]({facts['report_url']}) |")
    if facts.get("run_url"):
        label = "job log" if facts.get("report_url") else "job log and HTML report"
        out.append(f"| Run | [{label}]({facts['run_url']}) |")
    out += ["", "### What happened, step by step", "", "| Step | What the test did | Result |", "|---|---|---|"]
    for i, (key, title, what) in enumerate(STEPS, 1):
        rs = [r for r in rows if r[1] == key]
        if not rs:
            continue
        p = sum(r[0] == "PASS" for r in rs)
        extra = step_summary(key, rows)
        mark = "" if p == len(rs) else " :x:"
        out.append(f"| {i}. {title} | {what}{' Here ' + extra + '.' if extra else ''} | {p} of {len(rs)}{mark} |")
    pts = review_points(facts, rows, config, db, sandboxes)
    if pts:
        out += ["", "### Look at these before you approve", ""]
        out += [f"{i}. {t}" for i, (_, t) in enumerate(pts, 1)]
    if config:
        out += ["", "<details>", "<summary>Gateway configuration diff</summary>", "", "```diff"]
        out += [f"{s} {t}" for s, t in config] + ["```", "", "</details>"]
    if db:
        out += ["", "<details>", "<summary>Database diff</summary>", "", "```diff"]
        out += [f"{s} {t}" for s, t in db] + ["```", "", "</details>"]
    out += ["", "<details>", f"<summary>All {len(rows)} checks</summary>", "",
            "| Step | Result | Check | Evidence |", "|---|---|---|---|"]
    order = {k: i for i, (k, _, _) in enumerate(STEPS, 1)}
    for r in rows:
        ev = r[3].replace("|", "/")
        out.append(f"| {order.get(r[1], r[1])} | {r[0]} | {r[2]} | {ev} |")
    out += ["", "</details>", "",
            "**Not covered:** the web console is not swapped; a gateway pinned to an old image cannot be "
            "created through the API.", "",
            "<sub>Updated in place by each run of the E2E job \"OpenShell upgrade (opt-in)\". To run it again, keep "
            "`/pr-extend` and the `pr-environment/upgrade-test` label, then push a commit (re-running E2E "
            "replays the old event and skips this job). `/pr-destroy` frees the environment when you are done.</sub>", ""]
    return "\n".join(out)


CSS = """
:root { --bg:#fff; --fg:#1f2328; --muted:#59636e; --line:#d1d9e0; --card:#f6f8fa;
  --pass:#1a7f37; --pass-bg:#dafbe1; --fail:#cf222e; --fail-bg:#ffebe9; --warn:#9a6700; --warn-bg:#fff8c5;
  --old:#8250df; --new:#0969da; }
@media (prefers-color-scheme: dark) { :root { --bg:#0d1117; --fg:#e6edf3; --muted:#9198a1; --line:#3d444d;
  --card:#151b23; --pass:#3fb950; --pass-bg:#12261e; --fail:#f85149; --fail-bg:#2d1214; --warn:#d29922;
  --warn-bg:#272115; --old:#ab7df8; --new:#4493f8; } }
* { box-sizing:border-box; }
body { margin:0; background:var(--bg); color:var(--fg);
  font:15px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Helvetica,Arial,sans-serif; }
main { max-width:980px; margin:0 auto; padding:28px 20px 60px; }
h1 { font-size:24px; margin:0 0 4px; } h2 { font-size:18px; margin:32px 0 10px; }
.sub { color:var(--muted); margin:0 0 14px; }
.verdict { display:flex; flex-wrap:wrap; gap:6px 14px; align-items:center; padding:14px 18px;
  border-radius:10px; border:1px solid var(--line); margin:0 0 20px; }
.verdict.pass { background:var(--pass-bg); border-color:var(--pass); }
.verdict.fail { background:var(--fail-bg); border-color:var(--fail); }
.verdict .big { font-size:20px; font-weight:600; white-space:nowrap; }
.facts { display:grid; grid-template-columns:repeat(auto-fit,minmax(210px,1fr)); gap:10px; }
.fact { background:var(--card); border:1px solid var(--line); border-radius:8px; padding:10px 12px; }
.fact .k { color:var(--muted); font-size:12px; text-transform:uppercase; letter-spacing:.04em; }
.fact .v { font-weight:600; word-break:break-all; } .v.old { color:var(--old); } .v.new { color:var(--new); }
ol.steps { list-style:none; padding:0; display:grid; grid-template-columns:repeat(auto-fit,minmax(150px,1fr)); gap:8px; }
ol.steps li { border:1px solid var(--line); border-top:4px solid var(--pass); border-radius:8px;
  padding:8px 10px; background:var(--card); }
ol.steps li.fail { border-top-color:var(--fail); } ol.steps b { display:block; font-size:14px; }
.n { display:inline-block; min-width:22px; height:22px; border-radius:11px; background:var(--fg); color:var(--bg);
  text-align:center; font-size:12px; line-height:22px; font-weight:700; margin-right:6px; }
.c { color:var(--muted); font-size:13px; float:right; }
.pts { list-style:none; padding:0; margin:0; }
.pts li { border-left:4px solid var(--line); background:var(--card); padding:8px 12px; margin:6px 0; border-radius:0 8px 8px 0; }
.pts li.warn { border-color:var(--warn); background:var(--warn-bg); }
.pts li.fail { border-color:var(--fail); background:var(--fail-bg); }
svg { width:100%; height:auto; background:var(--card); border:1px solid var(--line); border-radius:8px; }
svg .axis { stroke:var(--line); stroke-width:2; } svg .gap { fill:var(--fail-bg); stroke:var(--fail); stroke-dasharray:4 3; }
svg .old { fill:var(--old); } svg .new { fill:var(--new); } svg .fail { fill:var(--bg); stroke:var(--fail); stroke-width:3; }
svg text { fill:var(--muted); font-size:12px; text-anchor:middle; } svg .gl { fill:var(--fail); font-weight:600; }
.legend span { margin-right:16px; color:var(--muted); font-size:13px; }
.dot { display:inline-block; width:10px; height:10px; border-radius:5px; margin-right:5px; vertical-align:middle; }
details { border:1px solid var(--line); border-radius:8px; margin:8px 0; }
summary { cursor:pointer; padding:10px 12px; font-weight:600; }
details > p, details > table { margin:0 12px 12px; }
table { border-collapse:collapse; width:100%; font-size:14px; } details > table { width:calc(100% - 24px); }
th, td { text-align:left; border-top:1px solid var(--line); padding:6px 8px; vertical-align:top; }
th { color:var(--muted); font-weight:600; font-size:12px; text-transform:uppercase; }
code { font:12.5px ui-monospace,SFMono-Regular,Menlo,monospace; word-break:break-word; }
.b { font-size:11px; font-weight:700; padding:2px 7px; border-radius:10px; }
.b.pass { color:var(--pass); background:var(--pass-bg); } .b.fail { color:var(--fail); background:var(--fail-bg); }
.b.skip { color:var(--warn); background:var(--warn-bg); }
.diff { font:12.5px ui-monospace,SFMono-Regular,Menlo,monospace; border:1px solid var(--line); border-radius:6px; overflow:auto; }
.d { padding:2px 10px; white-space:pre; } .d.add { background:var(--pass-bg); } .d.del { background:var(--fail-bg); }
footer { color:var(--muted); font-size:13px; margin-top:36px; border-top:1px solid var(--line); padding-top:12px; }
"""


def md_inline(text):
    """**bold** and `code` from the review points, as HTML."""
    t = html.escape(text)
    t = re.sub(r"\*\*(.+?)\*\*", r"<b>\1</b>", t)
    return re.sub(r"`(.+?)`", r"<code>\1</code>", t)


def probe_svg(probes, new_tag):
    if len(probes) < 2:
        return "<p class=\"sub\">No probe log was recorded.</p>"
    esc = html.escape
    t0, t1 = probes[0][0], probes[-1][0]
    W, H, PAD = 760, 120, 30
    x = lambda t: PAD + (t - t0) * (W - 2 * PAD) / max(1, t1 - t0)
    svg = [f'<svg viewBox="0 0 {W} {H}" role="img" aria-label="Client probes during the rollout">']
    ok = [p for p in probes if p[2]]
    if len(ok) >= 2:
        gap = max(((b[0] - a[0], a, b) for a, b in zip(ok, ok[1:])), key=lambda g: g[0])
        svg.append(f'<rect x="{x(gap[1][0]):.1f}" y="18" width="{max(2, x(gap[2][0]) - x(gap[1][0])):.1f}" height="62" class="gap"/>')
        svg.append(f'<text x="{(x(gap[1][0]) + x(gap[2][0])) / 2:.1f}" y="14" class="gl">longest gap {gap[0]} s</text>')
    svg.append(f'<line x1="{PAD}" y1="50" x2="{W - PAD}" y2="50" class="axis"/>')
    new = new_tag.lstrip("v")
    for sec, t, good, ver in probes:
        cls = "fail" if not good else ("new" if ver == new else "old")
        label = f"Connected {ver}" if good else "no answer"
        svg.append(f'<circle cx="{x(sec):.1f}" cy="50" r="6" class="{cls}"><title>{esc(t)} {esc(label)}</title></circle>')
    for sec, t, _, _ in (probes[0], probes[-1]):
        svg.append(f'<text x="{x(sec):.1f}" y="100">{esc(t)}</text>')
    svg.append("</svg>")
    return "".join(svg)


def page(facts, rows, probes, config, db, sandboxes):
    esc = html.escape
    passed = sum(r[0] == "PASS" for r in rows)
    failed = sum(r[0] == "FAIL" for r in rows)
    old, new = facts.get("old_tag") or "old version", facts.get("new_tag") or "new version"
    if not rows:
        vcls, vtext, vsub = "fail", "No checks ran", "The test stopped before its first check; see the job log."
    elif failed:
        vcls, vtext, vsub = "fail", f"Failed: {failed} of {len(rows)} checks", "Start with the points under Review."
    else:
        vcls, vtext = "pass", f"Passed: {passed} of {len(rows)} checks"
        vsub = "Existing gateways upgraded in place. Sandboxes, credentials, data and egress survived." + (" A new gateway works on the new version." if any(r[1] == "fresh" for r in rows) else "")
    cards, sections = [], []
    for i, (key, title, what) in enumerate(STEPS, 1):
        rs = [r for r in rows if r[1] == key]
        if not rs:
            continue
        p = sum(r[0] == "PASS" for r in rs)
        state = "pass" if p == len(rs) else "fail"
        cards.append(f'<li class="{state}"><span class="n">{i}</span><b>{esc(title)}</b><span class="c">{p}/{len(rs)}</span></li>')
        trs = "".join(f'<tr><td><span class="b {r[0].lower()}">{esc(r[0])}</span></td><td>{esc(r[2])}</td>'
                      f"<td><code>{esc(r[3])}</code></td></tr>" for r in rs)
        sections.append(f'<details{" open" if state == "fail" else ""}><summary><span class="n">{i}</span> {esc(title)} '
                        f'<span class="c">{p} of {len(rs)}</span></summary><p>{esc(what)}</p>'
                        f"<table><thead><tr><th>Result</th><th>Check</th><th>Evidence</th></tr></thead>"
                        f"<tbody>{trs}</tbody></table></details>")
    pts = review_points(facts, rows, config, db, sandboxes)
    pts_html = ("<ul class=\"pts\">" + "".join(f'<li class="{k}">{md_inline(t)}</li>' for k, t in pts) + "</ul>"
                if pts else "<p class=\"sub\">Nothing to review beyond the checks.</p>")
    diff_html = lambda lines: ('<div class="diff">' + "".join(
        f'<div class="d {"add" if s == "+" else "del"}">{s} {esc(t)}</div>' for s, t in lines) + "</div>"
        if lines else '<p class="sub">No difference.</p>')
    sb = "".join(f"<tr><td><code>{esc(n)}</code></td><td><code>{esc(img)}</code></td></tr>" for n, img in sandboxes)
    run = facts.get("run_url", "")
    fact = lambda k, v, cls="": f'<div class="fact"><div class="k">{k}</div><div class="v {cls}">{esc(v)}</div></div>'
    return f"""<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>OpenShell upgrade test: {esc(old)} to {esc(new)}</title><style>{CSS}</style></head>
<body><main>
<h1>OpenShell upgrade test</h1>
<p class="sub">Can gateways that already exist move from {esc(old)} to {esc(new)} without losing anything?</p>
<div class="verdict {vcls}"><span class="big">{esc(vtext)}</span><span>{esc(vsub)}</span></div>
<div class="facts">{fact("Environment", facts.get("environment", "-"))}{fact("Sandbox kernel", facts["kernel"]) if facts.get("kernel") else ""}{fact("Old stack", f"{old} · {facts.get('old_bundle', '-')}", "old")}{fact("New stack", f"{new} · {facts.get('new_bundle', '-')}", "new")}</div>
<h2>The steps</h2><ol class="steps">{"".join(cards)}</ol>
<h2>Review before you approve</h2>{pts_html}
<h2>What a client saw during the rollout</h2>
<p class="sub">A client asked the gateway for its status every second or two. Each dot is one answer. One call
can hang until its own 20-second timeout, so a gap is at least that long when one call hangs.</p>
{probe_svg(probes, new)}
<p class="legend"><span><i class="dot" style="background:var(--old)"></i>answered {esc(old)}</span>
<span><i class="dot" style="background:var(--new)"></i>answered {esc(new)}</span>
<span><i class="dot" style="border:2px solid var(--fail)"></i>no answer</span></p>
<h2>Gateway configuration diff</h2>{diff_html(config)}
<h2>Database diff</h2>{diff_html(db)}
<h2>Sandboxes that ran through the upgrade</h2>
<p class="sub">No restart. They keep the old supervisor until they are stopped and started; that is expected.</p>
<table><thead><tr><th>Pod</th><th>Image</th></tr></thead><tbody>{sb}</tbody></table>
<h2>Every check</h2>{"".join(sections)}
<footer>Not covered: the web console is not swapped; a gateway pinned to an old image cannot be created through the API.
Generated by <code>scripts/openshell-upgrade-test/render.py</code>{f' for <a href="{esc(run)}">this run</a>' if run else ""}.</footer>
</main></body></html>
"""


def main():
    d = Path(sys.argv[1])
    facts, rows, probes = load(d)
    config = diff_lines(read(d, "config.diff"))
    db = diff_lines(read(d, "db.diff"))
    sandboxes = [tuple((l.split(None, 1) + [""])[:2]) for l in read(d, "sandboxes.txt").splitlines() if l.strip()]
    (d / "comment.md").write_text(markdown(facts, rows, config, db, sandboxes))
    (d / "report.html").write_text(page(facts, rows, probes, config, db, sandboxes))


if __name__ == "__main__":
    main()
