#!/usr/bin/env bash
# hegel_report.sh — run property-based tests and generate a Markdown report.
#
# Usage:
#   HEGEL_COUNT=500 HEGEL_REPORT=report.md bash scripts/hegel_report.sh
#
# Environment variables:
#   HEGEL_COUNT   Number of trials per property test (default: 100)
#   HEGEL_REPORT  Output markdown file path (default: hegel_report.md)
#
# Requirements: python3, go

set -euo pipefail

HEGEL_COUNT="${HEGEL_COUNT:-100}"
HEGEL_REPORT="${HEGEL_REPORT:-hegel_report.md}"
mkdir -p "$(dirname "${HEGEL_REPORT}")"
TEST_PKG="./calculator/test/hegel/..."

# ── Pre-flight checks ─────────────────────────────────────────────────────────

if ! command -v python3 &>/dev/null; then
    echo "ERROR: python3 is required to generate the report." >&2
    exit 1
fi

echo "→ Verifying build with -tags hegel …"
if ! go test -tags hegel -count=0 "${TEST_PKG}" 2>&1; then
    echo "ERROR: build failed — fix compilation errors before running the report." >&2
    exit 1
fi
echo "  Build OK"

# ── Run tests ─────────────────────────────────────────────────────────────────

TMPFILE="$(mktemp /tmp/hegel_results_XXXXXX.jsonl)"
trap 'rm -f "${TMPFILE}"' EXIT

echo "→ Running property tests (${HEGEL_COUNT} trials each) …"
go test -tags hegel -v -json \
    "${TEST_PKG}" -args -rapid.checks="${HEGEL_COUNT}" 2>&1 | tee "${TMPFILE}" | \
    grep -E '"Action":"(pass|fail|skip)"' | \
    awk -F'"Test":"' '{if($2) {split($2,a,"\""); printf "  %-70s\n", a[1]}}' || true

echo ""

# ── Generate Markdown report (Python) ────────────────────────────────────────

python3 - "${TMPFILE}" "${HEGEL_REPORT}" "${HEGEL_COUNT}" <<'PYEOF'
import sys, json, re, datetime

jsonl_path  = sys.argv[1]
report_path = sys.argv[2]
count       = int(sys.argv[3])

# ── Priority registry ─────────────────────────────────────────────────────────
# Maps a function-name token (extracted from the test name after TestProp_) to
# a (priority, section) tuple.  Fuzz targets appear separately.

GROUPS = {
    # HIGH — core calculation safety invariants
    "CalculateReturnBytes":                  ("HIGH",   "Memory Calculation"),
    "FillResponseMessage":                   ("HIGH",   "Response Classification"),
    "CalculateLoadConnectionFactor":         ("HIGH",   "Resource Saturation"),
    "ParamInnoDBBufferPool":                 ("HIGH",   "InnoDB Buffer Pool"),
    "GetRedoLogFilesNumber":                 ("HIGH",   "Redo Log Sizing"),
    "GetGCacheLoad":                         ("HIGH",   "GCache Load Factor"),

    # MEDIUM — important parameter tuning
    "LoadValues":                            ("MEDIUM", "Load-Type Dispatch"),
    "LoadFloat":                             ("MEDIUM", "Load-Type Dispatch"),
    "ParamInnoDBIOCapacityMax":              ("MEDIUM", "InnoDB I/O Tuning"),
    "ParamInnoDBPurgeThreads":              ("MEDIUM", "InnoDB Purge Threads"),
    "ParamServerMaxConnections":             ("MEDIUM", "Server Parameters"),
    "ParamServerThreadCacheSize":            ("MEDIUM", "Server Parameters"),

    # LOW — utility / helpers
    "InBetweenFloat":                        ("LOW",    "Range Utilities"),
    "GetDimensionByID":                      ("LOW",    "Configuration Lookup"),
    "GetLoadByID":                           ("LOW",    "Configuration Lookup"),
    "CalculateOpenDimension":               ("LOW",    "Open Dimension"),
}

PRIORITY_ORDER = {"HIGH": 0, "MEDIUM": 1, "LOW": 2}
PRIORITY_BADGE = {
    "HIGH":   "🔴 HIGH",
    "MEDIUM": "🟡 MEDIUM",
    "LOW":    "🟢 LOW",
}

# ── Parse test results ────────────────────────────────────────────────────────

results  = {}   # test_name → {"action": pass|fail|skip, "output": [], "elapsed": float}
output_buf = {}

with open(jsonl_path) as f:
    for line in f:
        line = line.strip()
        if not line:
            continue
        try:
            ev = json.loads(line)
        except json.JSONDecodeError:
            continue

        test = ev.get("Test", "")
        if not test:
            continue

        action  = ev.get("Action", "")
        elapsed = ev.get("Elapsed", 0.0)
        output  = ev.get("Output", "")

        if test not in output_buf:
            output_buf[test] = []
        if output:
            output_buf[test].append(output)

        if action in ("pass", "fail", "skip"):
            results[test] = {
                "action":  action,
                "elapsed": elapsed,
                "output":  "".join(output_buf.get(test, [])),
            }

# ── Classify tests ────────────────────────────────────────────────────────────

def classify(test_name):
    """Return (priority, section, group_key) for a test name."""
    # Fuzz targets
    if test_name.startswith("Fuzz"):
        fn = test_name[len("Fuzz"):]
        for key in GROUPS:
            if fn.startswith(key):
                p, s = GROUPS[key]
                return p, s, key
        return "LOW", "Fuzz Targets", test_name

    # Property tests: TestProp_<FunctionName>_<Description>
    m = re.match(r"TestProp_([A-Za-z0-9]+)_", test_name)
    if m:
        fn = m.group(1)
        if fn in GROUPS:
            p, s = GROUPS[fn]
            return p, s, fn
    return "LOW", "Uncategorised", test_name

# ── Aggregate by (priority, section, group_key) ───────────────────────────────

sections = {}   # (priority, section) → {group_key → [result_dicts]}

for name, r in results.items():
    # Skip sub-tests (seed#N)
    if "/" in name:
        continue
    priority, section, group_key = classify(name)
    key = (priority, section)
    sections.setdefault(key, {}).setdefault(group_key, []).append({
        "name": name, **r
    })

failures = [
    {"name": n, **r}
    for n, r in results.items()
    if r["action"] == "fail" and "/" not in n
]

total_tests  = sum(len(ts) for s in sections.values() for ts in s.values())
total_pass   = sum(1 for n, r in results.items() if r["action"] == "pass" and "/" not in n)
total_fail   = len(failures)
total_skip   = sum(1 for n, r in results.items() if r["action"] == "skip" and "/" not in n)

counts_by_priority = {}
for (pri, sec), groups in sections.items():
    for gk, tests in groups.items():
        p_pass = sum(1 for t in tests if t["action"] == "pass")
        p_fail = sum(1 for t in tests if t["action"] == "fail")
        counts_by_priority.setdefault(pri, {"pass": 0, "fail": 0})
        counts_by_priority[pri]["pass"] += p_pass
        counts_by_priority[pri]["fail"] += p_fail

# ── Render Markdown ───────────────────────────────────────────────────────────

now = datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%d %H:%M UTC")

lines = []
w = lines.append

w("# MySQL Operator Calculator — Property-Based Test Report")
w("")
w(f"| | |")
w(f"|---|---|")
w(f"| **Generated** | {now} |")
w(f"| **Build tag** | `hegel` (engine: pgregory.net/rapid) |")
w(f"| **Trials per test** | {count} |")
w(f"| **Total tests** | {total_tests} |")
w(f"| **Pass / Fail / Skip** | {total_pass} / {total_fail} / {total_skip} |")
w("")

# Priority legend
w("## Priority Legend")
w("")
w("| Badge | Meaning |")
w("|-------|---------|")
w("| 🔴 HIGH | Critical calculation safety invariants — a failure here means wrong MySQL configs could be generated |")
w("| 🟡 MEDIUM | Important parameter-tuning properties — a failure degrades configuration quality |")
w("| 🟢 LOW | Utility and helper function correctness — a failure is contained to one helper |")
w("")

# Summary table
w("## Summary by Priority")
w("")
w("| Priority | Tests | Pass | Fail | Status |")
w("|----------|-------|------|------|--------|")
for pri in ["HIGH", "MEDIUM", "LOW"]:
    c = counts_by_priority.get(pri, {"pass": 0, "fail": 0})
    total = c["pass"] + c["fail"]
    status = "✅" if c["fail"] == 0 else "❌"
    w(f"| {PRIORITY_BADGE[pri]} | {total} | {c['pass']} | {c['fail']} | {status} |")
w("")

# Results by section
w("## Results by Section")
w("")

for pri in ["HIGH", "MEDIUM", "LOW"]:
    matching = [(sec, groups) for (p, sec), groups in sections.items() if p == pri]
    if not matching:
        continue

    w(f"### {PRIORITY_BADGE[pri]}")
    w("")

    for section, groups in sorted(matching):
        w(f"#### {section}")
        w("")
        w("| Test | Trials | Result | Elapsed |")
        w("|------|--------|--------|---------|")
        for gk in sorted(groups):
            for t in sorted(groups[gk], key=lambda x: x["name"]):
                icon    = "✅" if t["action"] == "pass" else ("⏭️" if t["action"] == "skip" else "❌")
                elapsed = f"{t['elapsed']*1000:.1f} ms"
                w(f"| `{t['name']}` | {count} | {icon} {t['action'].upper()} | {elapsed} |")
        w("")

# Failure details
if failures:
    w("## ❌ Failure Details")
    w("")
    failures.sort(key=lambda f: PRIORITY_ORDER.get(classify(f["name"])[0], 99))
    for f in failures:
        pri, sec, gk = classify(f["name"])
        w(f"### `{f['name']}`")
        w(f"**Priority:** {PRIORITY_BADGE[pri]}  **Section:** {sec}")
        w("")
        if f["output"].strip():
            w("```")
            w(f["output"].strip())
            w("```")
        w("")
        w("**Re-run this test:**")
        w("```bash")
        w(f'go test -tags hegel -v -run "{f["name"]}" ./calculator/test/hegel/...')
        w("```")
        w("")
else:
    w("## ✅ All Tests Passed")
    w("")
    w("No failures detected across all property checks.")
    w("")

# Fuzz run hint
w("## Running the Fuzz Targets")
w("")
w("The two fuzz targets (`FuzzCalculateReturnBytes`, `FuzzFillResponseMessage`) run as")
w("seed-corpus unit tests during `go test`. To run the full fuzzer:")
w("")
w("```bash")
w("# Fuzz CalculateReturnBytes for 60 seconds")
w("go test -tags hegel -fuzz=FuzzCalculateReturnBytes -fuzztime=60s ./calculator/test/hegel/...")
w("")
w("# Fuzz FillResponseMessage for 60 seconds")
w("go test -tags hegel -fuzz=FuzzFillResponseMessage  -fuzztime=60s ./calculator/test/hegel/...")
w("```")
w("")

report = "\n".join(lines) + "\n"
with open(report_path, "w") as fh:
    fh.write(report)

print(f"Report written to {report_path}")
print(f"  {total_tests} tests: {total_pass} pass, {total_fail} fail, {total_skip} skip")
PYEOF
