#!/bin/bash
# tui-test-lib.sh - shared helpers for tmux-based LazyAzure TUI integration tests.
#
# Source this file from scripts/test-*.sh:
#   source "$(dirname "$0")/tui-test-lib.sh"
#
# Design principles:
#   - Per-run isolation: unique tmux session name, private TEST_TMPDIR for all
#     capture files, and a private HOME for the app so its debug log
#     ($TEST_TMPDIR/home/.lazyazure/debug.log) belongs to THIS run only.
#   - Polling-first synchronization: wait_for / wait_for_not / wait_for_log
#     replace fixed sleeps. They also act as liveness assertions: a hung app
#     never produces the expected frame/log line, so the wait times out and
#     the test FAILS (a hung app must not pass by showing its last frame).
#   - Concrete assertions: assert on exact item names, selection highlight
#     (blue background \e[44m), and frame colors (green \e[32m = active),
#     never on "something changed".
#
# Requires: tmux, bash, GNU sed/awk (all present in CI and dev environments).

# Guard against double-sourcing.
if [ -n "${_TUI_TEST_LIB:-}" ]; then
  return 0 2>/dev/null || exit 0
fi
_TUI_TEST_LIB=1

set -u
set -o pipefail

# ---------------------------------------------------------------------------
# Per-run isolation
# ---------------------------------------------------------------------------

TEST_TMPDIR=$(mktemp -d "${TMPDIR:-/tmp}/lazyazure-test.XXXXXX")
SESSION="lazyazure-test-$$-$RANDOM"
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DEBUG_LOG="$TEST_TMPDIR/home/.lazyazure/debug.log"

# Terminal dimensions (fixed for deterministic layout). start_app may override.
# Width 140 so the full status bar (incl. trailing item counts) is not truncated.
TUI_WIDTH=140
TUI_HEIGHT=30

# 1-based sed line ranges of the list panels' item rows, computed from the
# fixed dimensions using the same layout math as gui.setupViews():
#   auth height 5, status bar 2, remaining split 20% subs / 30% RGs / rest res.
SUB_LINES=""
RG_LINES=""
RES_LINES=""

TESTS_PASSED=0
TEST_NAME="${TEST_NAME:-$(basename "$0")}"

# Literal ESC character for ANSI-aware patterns (grep -E does not interpret
# \x1b; building the pattern with printf works on GNU and BSD grep alike).
_ESC=$(printf '\033')

# Colors for test output
_C_GREEN='\033[0;32m'
_C_RED='\033[0;31m'
_C_YELLOW='\033[0;33m'
_C_NC='\033[0m'

cleanup() {
  local rc=$?
  tmux kill-session -t "$SESSION" 2>/dev/null || true
  echo ""
  if [ "$rc" -eq 0 ]; then
    echo -e "${_C_GREEN}✓ $TEST_NAME: all $TESTS_PASSED assertions passed${_C_NC}"
  else
    echo -e "${_C_RED}✗ $TEST_NAME: FAILED (exit $rc, $TESTS_PASSED assertions passed before failure)${_C_NC}"
  fi
  rm -rf "$TEST_TMPDIR"
  exit "$rc"
}
trap cleanup EXIT

# ---------------------------------------------------------------------------
# Logging / assertions
# ---------------------------------------------------------------------------

pass() {
  TESTS_PASSED=$((TESTS_PASSED + 1))
  echo -e "  ${_C_GREEN}✓${_C_NC} $1"
}

# dump_pane prints the current pane content and the tail of the per-run debug
# log so failures can be diagnosed from CI output alone.
dump_pane() {
  echo -e "${_C_YELLOW}--- pane content ($SESSION) ---${_C_NC}" >&2
  tmux capture-pane -t "$SESSION" -p >&2 2>/dev/null || true
  if [ -f "$DEBUG_LOG" ]; then
    echo -e "${_C_YELLOW}--- debug log (last 20 lines) ---${_C_NC}" >&2
    tail -20 "$DEBUG_LOG" >&2 || true
  fi
}

# fail prints a message, dumps context, and exits non-zero (fail fast).
fail() {
  echo -e "  ${_C_RED}✗ FAIL: $1${_C_NC}" >&2
  dump_pane
  exit 1
}

# ---------------------------------------------------------------------------
# Capture helpers (all files live under TEST_TMPDIR)
# ---------------------------------------------------------------------------

# capture <filename> - plain text pane capture.
capture() {
  tmux capture-pane -t "$SESSION" -p >"$TEST_TMPDIR/$1"
}

# capture_ansi <filename> - pane capture preserving ANSI escape sequences.
capture_ansi() {
  tmux capture-pane -t "$SESSION" -e -p >"$TEST_TMPDIR/$1"
}

# ---------------------------------------------------------------------------
# Polling-based synchronization (replaces fixed sleeps; asserts liveness)
# ---------------------------------------------------------------------------

# wait_for <regex> [timeout_seconds]
# Poll the pane every 0.1s until grep -E matches. On timeout: dump pane, FAIL.
wait_for() {
  local regex=$1 timeout=${2:-10}
  local deadline=$((SECONDS + timeout))
  while true; do
    if tmux capture-pane -t "$SESSION" -p 2>/dev/null | grep -qE -- "$regex"; then
      return 0
    fi
    if [ "$SECONDS" -ge "$deadline" ]; then
      fail "wait_for timed out after ${timeout}s waiting for: $regex"
    fi
    sleep 0.1
  done
}

# wait_for_not <regex> [timeout_seconds]
# Poll until the regex NO LONGER matches the pane (e.g. loading indicator
# cleared, search bar hidden). On timeout: dump pane, FAIL.
wait_for_not() {
  local regex=$1 timeout=${2:-10}
  local deadline=$((SECONDS + timeout))
  while true; do
    if ! tmux capture-pane -t "$SESSION" -p 2>/dev/null | grep -qE -- "$regex"; then
      return 0
    fi
    if [ "$SECONDS" -ge "$deadline" ]; then
      fail "wait_for_not timed out after ${timeout}s, still matches: $regex"
    fi
    sleep 0.1
  done
}

# wait_for_log <regex> [min_count] [timeout_seconds]
# Poll the per-run debug log until at least min_count lines match. Useful to
# synchronize on async completion markers (e.g. refresh finished) that are
# not reliably visible on screen. The log is per-run (private HOME), so a
# match can never come from a previous test run.
wait_for_log() {
  local regex=$1 min_count=${2:-1} timeout=${3:-10}
  local deadline=$((SECONDS + timeout)) n
  while true; do
    if [ -f "$DEBUG_LOG" ]; then
      n=$(grep -cE -- "$regex" "$DEBUG_LOG" 2>/dev/null || true)
      if [ "${n:-0}" -ge "$min_count" ]; then
        return 0
      fi
    fi
    if [ "$SECONDS" -ge "$deadline" ]; then
      fail "wait_for_log timed out after ${timeout}s waiting for >=$min_count matches of: $regex"
    fi
    sleep 0.1
  done
}

# wait_for_selected <panel> <name> [timeout_seconds]
# Poll until the panel's blue highlight is on the given item. This is the
# definitive "all pending navigation keys were processed" signal: item names
# alone can already be visible mid-scroll, but the final selection only
# exists once the last key event has been handled.
wait_for_selected() {
  local panel=$1 name=$2 timeout=${3:-10}
  local deadline=$((SECONDS + timeout))
  while true; do
    if [ "$(selected_item "$panel")" = "$name" ]; then
      return 0
    fi
    if [ "$SECONDS" -ge "$deadline" ]; then
      fail "wait_for_selected timed out after ${timeout}s: $panel selection never became '$name'"
    fi
    sleep 0.1
  done
}

# ---------------------------------------------------------------------------
# Key sending
# ---------------------------------------------------------------------------

# send <keys...> - tmux send-keys wrapper.
send() {
  tmux send-keys -t "$SESSION" "$@"
}

# send_repeat <key> <count> - send a key repeatedly in chunks. A tiny sleep
# between chunks keeps the input buffer happy; synchronization on the RESULT
# must still be done with wait_for, never with sleeps.
send_repeat() {
  local key=$1 count=$2 i
  while [ "$count" -gt 0 ]; do
    local batch=()
    for ((i = 0; i < 10 && count > 0; i++, count--)); do
      batch+=("$key")
    done
    tmux send-keys -t "$SESSION" "${batch[@]}"
    [ "$count" -gt 0 ] && sleep 0.05
  done
  return 0
}

# ---------------------------------------------------------------------------
# App lifecycle
# ---------------------------------------------------------------------------

# compute_geometry - derive panel item row ranges from TUI_WIDTH/TUI_HEIGHT.
compute_geometry() {
  local remaining=$((TUI_HEIGHT - 5 - 2))
  local subH=$((remaining / 5))
  local rgH=$((remaining * 3 / 10))
  SUB_LINES="8,$((6 + subH))p"
  RG_LINES="$((9 + subH)),$((7 + subH + rgH))p"
  RES_LINES="$((10 + subH + rgH)),$((TUI_HEIGHT - 2))p"
}

# start_app <demo_mode> [width] [height]
# Launch the app in a fresh tmux session with a private HOME (per-run debug
# log) and fixed dimensions. The trailing echo marker lets tests verify the
# process actually exited (and with which code). Blocks until subscriptions
# are loaded.
start_app() {
  local mode=$1
  TUI_WIDTH=${2:-120}
  TUI_HEIGHT=${3:-30}
  compute_geometry
  mkdir -p "$TEST_TMPDIR/home"
  tmux new-session -d -s "$SESSION" -x "$TUI_WIDTH" -y "$TUI_HEIGHT"
  tmux send-keys -t "$SESSION" \
    "cd '$REPO_ROOT' && HOME='$TEST_TMPDIR/home' LAZYAZURE_DEBUG=1 LAZYAZURE_DEMO=$mode ./lazyazure; echo LAZYAZURE_EXITED:\$?" Enter
  local expected_subs=2
  [ "$mode" = "2" ] && expected_subs=15
  wait_for "Subs: $expected_subs" 15
}

# stop_app - kill the tmux session (used between scenarios needing a fresh app).
stop_app() {
  tmux kill-session -t "$SESSION" 2>/dev/null || true
}

# ---------------------------------------------------------------------------
# Panel content helpers
# ---------------------------------------------------------------------------

_panel_range() {
  case "$1" in
  subscriptions) echo "$SUB_LINES" ;;
  resourcegroups) echo "$RG_LINES" ;;
  resources) echo "$RES_LINES" ;;
  *) fail "unknown panel: $1" ;;
  esac
}

# Strip ANSI codes, extract the sidebar cell (between the first two │), trim.
_strip_sidebar() {
  sed "s/${_ESC}\[[0-9;]*m//g" | awk -F'│' '{print $2}' | sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//'
}

# panel_items <panel> - visible item display strings (non-empty lines).
panel_items() {
  capture plain.txt
  sed -n "$(_panel_range "$1")" "$TEST_TMPDIR/plain.txt" | _strip_sidebar | grep -v '^$' || true
}

# panel_names <panel> - visible item names with the gray " (suffix)" removed.
panel_names() {
  panel_items "$1" | sed 's/ (.*//'
}

# selected_item <panel> - name of the highlighted (selected) item, extracted
# from the blue-background highlight (\e[44m) in an ANSI capture. Empty if no
# line is highlighted.
selected_item() {
  capture_ansi ansi.txt
  local esc
  esc=$(printf '\033')
  sed -n "$(_panel_range "$1")" "$TEST_TMPDIR/ansi.txt" |
    grep -F "${esc}[44m" | head -1 | _strip_sidebar | sed 's/ (.*//' || true
}

# selected_row <panel> - 1-based row of the highlighted line within the
# panel's visible window (empty if nothing highlighted). Used to assert the
# cursor stays at the same position across a refresh.
selected_row() {
  capture_ansi ansi.txt
  local esc
  esc=$(printf '\033')
  sed -n "$(_panel_range "$1")" "$TEST_TMPDIR/ansi.txt" |
    grep -nF "${esc}[44m" | head -1 | cut -d: -f1 || true
}

# ---------------------------------------------------------------------------
# Assertions
# ---------------------------------------------------------------------------

# assert_contains <regex> <description> - whole-pane text assertion.
assert_contains() {
  capture plain.txt
  if grep -qE -- "$1" "$TEST_TMPDIR/plain.txt"; then
    pass "$2"
  else
    fail "$2 (pane does not match: $1)"
  fi
}

# assert_not_contains <regex> <description>
assert_not_contains() {
  capture plain.txt
  if grep -qE -- "$1" "$TEST_TMPDIR/plain.txt"; then
    fail "$2 (pane unexpectedly matches: $1)"
  else
    pass "$2"
  fi
}

# assert_panel_names <panel> <name...> - EXACT visible item names (in order).
# This is the strong form of "the list scrolled correctly": a status message
# change or unrelated redraw cannot satisfy it.
assert_panel_names() {
  local panel=$1
  shift
  local actual expected
  actual=$(panel_names "$panel")
  expected=$(printf '%s\n' "$@")
  if [ "$actual" = "$expected" ]; then
    pass "$panel shows exactly: $*"
  else
    echo "expected: [$expected]" >&2
    echo "actual:   [$actual]" >&2
    fail "$panel visible items differ from expected"
  fi
}

# assert_panel_contains <panel> <regex> <description>
assert_panel_contains() {
  local items
  items=$(panel_items "$1")
  if echo "$items" | grep -qE -- "$2"; then
    pass "$3"
  else
    fail "$3 ($1 panel does not match: $2)"
  fi
}

# assert_panel_not_contains <panel> <regex> <description>
assert_panel_not_contains() {
  local items
  items=$(panel_items "$1")
  if echo "$items" | grep -qE -- "$2"; then
    fail "$3 ($1 panel unexpectedly matches: $2)"
  else
    pass "$3"
  fi
}

# assert_selected <panel> <name> - the blue highlight is on the given item.
assert_selected() {
  local actual
  actual=$(selected_item "$1")
  if [ "$actual" = "$2" ]; then
    pass "$1 selection is '$2'"
  else
    fail "$1 selection: expected '$2', got '${actual:-<no highlight>}'"
  fi
}

# assert_selected_row <panel> <row> <description>
assert_selected_row() {
  local actual
  actual=$(selected_row "$1")
  if [ "$actual" = "$2" ]; then
    pass "$3"
  else
    fail "$3 (highlight row: expected $2, got ${actual:-<none>})"
  fi
}

# Frame color assertions. Empirically verified rendering (tmux capture -e):
# the SGR immediately AFTER a panel title is the frame color - green \e[32m
# when the panel is active, white \e[37m when inactive. For the main panel
# the frame color follows the "- JSON" tab label, and the active Summary tab
# is bold (\e[1m). Checking the color next to the title (instead of "any
# green on the line") avoids false positives from the main panel's frame
# sharing the same terminal rows.
assert_panel_active() {
  capture_ansi ansi.txt
  local pattern
  case "$1" in
  subscriptions) pattern=" Subscriptions ${_ESC}\[32m" ;;
  resourcegroups) pattern=" Resource Groups ${_ESC}\[32m" ;;
  resources) pattern=" Resources ${_ESC}\[32m" ;;
  main) pattern="- JSON${_ESC}\[32m" ;;
  *) fail "unknown panel: $1" ;;
  esac
  if grep -qE -- "$pattern" "$TEST_TMPDIR/ansi.txt"; then
    pass "$1 panel frame is green (active)"
  else
    fail "$1 panel frame is NOT green (expected active)"
  fi
  if [ "$1" = "main" ]; then
    if grep -qE -- "${_ESC}\[1mSummary" "$TEST_TMPDIR/ansi.txt"; then
      pass "main panel Summary tab is bold (active)"
    else
      fail "main panel Summary tab is not bold (expected active)"
    fi
  fi
}

assert_panel_inactive() {
  capture_ansi ansi.txt
  local pattern
  case "$1" in
  subscriptions) pattern=" Subscriptions ${_ESC}\[37m" ;;
  resourcegroups) pattern=" Resource Groups ${_ESC}\[37m" ;;
  resources) pattern=" Resources ${_ESC}\[37m" ;;
  main) pattern="- JSON${_ESC}\[37m" ;;
  *) fail "unknown panel: $1" ;;
  esac
  if grep -qE -- "$pattern" "$TEST_TMPDIR/ansi.txt"; then
    pass "$1 panel frame is white (inactive)"
  else
    fail "$1 panel frame is NOT white (expected inactive)"
  fi
}

# assert_status <regex> <description> - assertion on the status bar (last line).
assert_status() {
  capture plain.txt
  if tail -1 "$TEST_TMPDIR/plain.txt" | grep -qE -- "$1"; then
    pass "$2"
  else
    fail "$2 (status bar does not match: $1)"
  fi
}

# check_debug_log - inspect the PER-RUN debug log. Fails only on real crash /
# hang indicators (panic, fatal, deadlock, data race). Generic "error" lines
# are NOT failures: expected error-path logging is legitimate.
check_debug_log() {
  if [ ! -f "$DEBUG_LOG" ]; then
    fail "per-run debug log not found: $DEBUG_LOG (LAZYAZURE_DEBUG/HOME isolation broken?)"
  fi
  local hits
  hits=$(grep -inE 'panic|fatal|deadlock|DATA RACE' "$DEBUG_LOG" || true)
  if [ -n "$hits" ]; then
    echo "$hits" >&2
    fail "crash/hang indicators found in per-run debug log"
  fi
  pass "debug log clean (no panic/fatal/deadlock indicators)"
}

# finish - print summary and exit successfully (cleanup trap runs).
finish() {
  exit 0
}
