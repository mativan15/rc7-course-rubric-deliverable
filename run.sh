#!/bin/bash
### COMMON SETUP; DO NOT MODIFY ###
set -e
# --- CONFIGURE THIS SECTION ---
# Replace this with your command to run all tests
run_all_tests() {
echo "Running all tests..."
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" && pwd)"
TEST_DIR="$SCRIPT_DIR/tests"
STDOUT_F="$SCRIPT_DIR/stdout"
STDERR_F="$SCRIPT_DIR/stderr"
export PATH="/usr/local/go/bin:/opt/homebrew/bin:/usr/local/bin:${PATH:-}"
shopt -s nullglob
total=0
for f in "$TEST_DIR"/*_test.go; do
  [[ -f "$f" ]] || continue
  n=$(grep -E '^func Test' "$f" 2>/dev/null | wc -l | tr -d ' \t')
  total=$((total + n))
done
: >"$STDOUT_F"
: >"$STDERR_F"

install_go_toolchain() {
  local ver="1.22.10"
  local goos goarch base url tgz
  case "$(uname -s)" in
    Darwin) goos=darwin ;;
    Linux) goos=linux ;;
    *)
      echo "error: unsupported OS for automatic Go install: $(uname -s)" >>"$STDERR_F"
      return 1
      ;;
  esac
  case "$(uname -m)" in
    x86_64|amd64) goarch=amd64 ;;
    arm64|aarch64) goarch=arm64 ;;
    *)
      echo "error: unsupported CPU for automatic Go install: $(uname -m)" >>"$STDERR_F"
      return 1
      ;;
  esac
  base="$SCRIPT_DIR/.go-toolchain"
  url="https://go.dev/dl/go${ver}.${goos}-${goarch}.tar.gz"
  tgz="$base/go.tar.gz"
  mkdir -p "$base" || { echo "error: cannot create $base" >>"$STDERR_F"; return 1; }
  rm -rf "$base/go" || true
  echo "Downloading $url ..." >>"$STDERR_F"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL "$url" -o "$tgz" || { echo "error: curl failed to download Go" >>"$STDERR_F"; return 1; }
  elif command -v wget >/dev/null 2>&1; then
    wget -q "$url" -O "$tgz" || { echo "error: wget failed to download Go" >>"$STDERR_F"; return 1; }
  else
    echo "error: need curl or wget to download Go automatically" >>"$STDERR_F"
    return 1
  fi
  tar -C "$base" -xzf "$tgz" || { echo "error: tar failed extracting Go" >>"$STDERR_F"; return 1; }
  rm -f "$tgz" || true
  export PATH="$base/go/bin:$PATH"
  [[ -x "$base/go/bin/go" ]] || { echo "error: extracted Go missing bin/go" >>"$STDERR_F"; return 1; }
  echo "Go $ver installed at $base/go" >>"$STDERR_F"
  return 0
}

HAVE_GO=0
if [[ -x "$SCRIPT_DIR/.go-toolchain/go/bin/go" ]]; then
  export PATH="$SCRIPT_DIR/.go-toolchain/go/bin:$PATH"
fi
if command -v go >/dev/null 2>&1; then
  HAVE_GO=1
else
  echo "No go on PATH; installing Go 1.22.10 under $SCRIPT_DIR/.go-toolchain ..." >>"$STDERR_F"
  if install_go_toolchain && command -v go >/dev/null 2>&1; then
    HAVE_GO=1
  else
    echo "error: could not install or locate Go. Install Go 1.22+ manually from https://go.dev/dl/" >>"$STDERR_F"
    HAVE_GO=0
  fi
fi

NAMES_TMP="$SCRIPT_DIR/.test_names.tmp"
python3 - "$TEST_DIR" >"$NAMES_TMP" <<'LISTPY'
import glob
import os
import re
import sys

test_dir = sys.argv[1]
pat = re.compile(r"^func (Test[A-Za-z0-9_]+)\s*\(")
names = []
if os.path.isdir(test_dir):
    for path in sorted(glob.glob(os.path.join(test_dir, "*_test.go"))):
        try:
            with open(path, encoding="utf-8", errors="replace") as fh:
                for line in fh:
                    ls = line.lstrip()
                    m = pat.match(ls)
                    if m:
                        names.append(m.group(1))
                    elif ls.startswith("func Test"):
                        head = ls.split("(", 1)[0].split()
                        if len(head) >= 2 and head[1].startswith("Test"):
                            names.append(head[1])
        except OSError:
            pass
print("\n".join(sorted(set(names))))
LISTPY

gexit=0
if [[ ! -d "$TEST_DIR" ]]; then
  echo "error: missing tests directory: $TEST_DIR" >>"$STDERR_F"
  gexit=1
elif [[ "$HAVE_GO" -eq 0 ]]; then
  gexit=127
else
  echo "Running each Test* in a separate 'go test -run ^Name\$' invocation so every test is started by the Go runner." >>"$STDERR_F"
  if [[ ! -s "$NAMES_TMP" ]]; then
    ( cd "$TEST_DIR" && go test -json -timeout=180s -count=1 ./... >"$STDOUT_F" 2>>"$STDERR_F" ) || gexit=$?
  else
    : >"$STDOUT_F"
    while IFS= read -r tname || [[ -n "$tname" ]]; do
      tname="${tname//$'\r'/}"
      [[ -z "$tname" ]] && continue
      echo "----- go test -run ^${tname}\$ -----" >>"$STDERR_F"
      ( cd "$TEST_DIR" && go test -json -timeout=180s -count=1 -run "^${tname}\$" ./... >>"$STDOUT_F" 2>>"$STDERR_F" ) || gexit=1
    done <"$NAMES_TMP"
  fi
fi
python3 - "$STDOUT_F" "$STDERR_F" "$total" "$gexit" "$TEST_DIR" "$NAMES_TMP" <<'PY'
import glob
import json
import os
import re
import sys

stdout_f, stderr_f, total_s, gexit_s, test_dir, names_f = sys.argv[1:7]
total_bash = int(total_s)
gexit = int(gexit_s)

names = []
if os.path.isfile(names_f):
    with open(names_f, encoding="utf-8", errors="replace") as nf:
        names = [ln.strip().replace("\r", "") for ln in nf if ln.strip()]
if not names and os.path.isdir(test_dir):
    pat = re.compile(r"^func (Test[A-Za-z0-9_]+)\s*\(")
    for path in sorted(glob.glob(os.path.join(test_dir, "*_test.go"))):
        try:
            with open(path, encoding="utf-8", errors="replace") as fh:
                for line in fh:
                    ls = line.lstrip()
                    m = pat.match(ls)
                    if m:
                        names.append(m.group(1))
                    elif ls.startswith("func Test"):
                        head = ls.split("(", 1)[0].split()
                        if len(head) >= 2 and head[1].startswith("Test"):
                            names.append(head[1])
        except OSError:
            pass
    names = sorted(set(names))

build_fail = False
state = {}
try:
    with open(stdout_f, encoding="utf-8", errors="replace") as fh:
        for line in fh:
            line = line.strip()
            if not line:
                continue
            try:
                o = json.loads(line)
            except json.JSONDecodeError:
                continue
            if o.get("FailedBuild"):
                build_fail = True
            act = o.get("Action")
            pkg = o.get("Package")
            tst = o.get("Test")
            if act == "fail" and pkg and not tst:
                build_fail = True
            if not tst:
                continue
            if act in ("pass", "fail", "skip"):
                state[tst] = act
except OSError:
    build_fail = True

executed = len(state)
total = len(names) if names else total_bash
force_all_fail = build_fail or (total > 0 and executed == 0 and gexit != 0)

lines = []
passed = failed = skipped = errored = 0
executed_count = 0
for name in names:
    if force_all_fail:
        st = "FAIL"
        note = "[not executed — package/toolchain never reached tests]"
    elif name not in state:
        st = "FAIL"
        note = "[not executed — no pass/fail/skip event for this name in JSON]"
    elif state[name] == "pass":
        st = "PASS"
        note = "[executed — passed]"
        executed_count += 1
    elif state[name] == "fail":
        st = "FAIL"
        note = "[executed — failed]"
        executed_count += 1
    elif state[name] == "skip":
        st = "SKIP"
        note = "[executed — skipped]"
        executed_count += 1
    else:
        st = "FAIL"
        note = "[not executed — unknown state]"
    lines.append(f"{st:6}  {name}  {note}")
    if st == "PASS":
        passed += 1
    elif st == "SKIP":
        skipped += 1
    elif st == "FAIL":
        failed += 1

if not names and total_bash > 0:
    failed = total_bash
    passed = skipped = errored = 0

block = (
    "\n========== PER-TEST RESULTS (every Test* in tests/*_test.go) ==========\n"
    + (
        f"(Each test was invoked with its own: go test -count=1 -run ^Name$ when names exist.)\n"
        f"Tests with runner events this run: {executed_count} / {len(names) if names else total}\n"
    )
    + ("\n".join(lines) if lines else "(no Test* functions found in *_test.go)")
    + "\n========== END PER-TEST RESULTS ==========\n"
)
for path in (stdout_f, stderr_f):
    with open(path, "a", encoding="utf-8") as out:
        out.write(block)

print()
print("========== TEST SUMMARY ==========")
print(f"Total cases: {total}")
print(f"Executed (Go runner reported pass/fail/skip): {executed_count}")
print(f"Passed:  {passed}")
print(f"Failed:  {failed}")
print(f"Skipped: {skipped}")
print(f"Errored: {errored}")
print("==================================")
PY
rm -f "$NAMES_TMP"
echo "----- stdout ($STDOUT_F) -----"
cat "$STDOUT_F"
echo "----- stderr ($STDERR_F) -----"
cat "$STDERR_F" >&2
true
}
# --- END CONFIGURATION SECTION ---
### COMMON EXECUTION; DO NOT MODIFY ###
run_all_tests