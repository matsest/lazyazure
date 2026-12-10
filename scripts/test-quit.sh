#!/bin/bash
# test-quit.sh - quit key end-to-end tests (tmux).
#
# Verifies Ctrl+C quits from every panel (subscriptions, resourcegroups,
# resources, main) and while search input is active, and that 'q' quits from
# each list panel and main. Each scenario starts a FRESH app.
#
# "Actually exited" is verified, not assumed: the app is launched with a
# trailing `echo LAZYAZURE_EXITED:$?` shell marker, and the test waits for
# `LAZYAZURE_EXITED:0` to appear in the pane. A hung app never prints the
# marker (wait_for times out -> FAIL); a crash prints a non-zero code (also
# FAIL). The per-run debug log is checked for crash/hang indicators too.

source "$(dirname "$0")/tui-test-lib.sh"

echo ""
echo "=== Testing Quit Keys (DEMO=1, 140x40) ==="
echo "Session: $SESSION"

# goto_panel <panel> - navigate from the initial subscriptions panel.
goto_panel() {
  case "$1" in
  subscriptions) ;;
  resourcegroups)
    send Enter
    wait_for "RGs: 4"
    ;;
  resources)
    send Enter
    wait_for "RGs: 4"
    send Enter
    wait_for "Resources: 3"
    ;;
  main)
    send Enter
    wait_for "RGs: 4"
    send Enter
    wait_for "Resources: 3"
    send Enter
    wait_for "Tab: Back to List"
    ;;
  esac
}

# scenario <description> <panel> <search_active:0|1> <quit keys...>
scenario() {
  local desc=$1 panel=$2 search=$3
  shift 3
  echo ""
  echo "Scenario: $desc"
  stop_app
  start_app 1 140 40
  goto_panel "$panel"
  if [ "$search" = "1" ]; then
    send "/"
    wait_for '/_'
  fi
  send "$@"
  wait_for 'LAZYAZURE_EXITED:0' 10
  pass "app process exited with code 0 ($desc)"
  check_debug_log
}

scenario "Ctrl+C from subscriptions" subscriptions 0 C-c
scenario "Ctrl+C from resourcegroups" resourcegroups 0 C-c
scenario "Ctrl+C from resources" resources 0 C-c
scenario "Ctrl+C from main" main 0 C-c
scenario "Ctrl+C while search is active" subscriptions 1 C-c
scenario "q from subscriptions" subscriptions 0 q
scenario "q from resourcegroups" resourcegroups 0 q
scenario "q from resources" resources 0 q
scenario "q from main" main 0 q

finish
