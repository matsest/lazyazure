#!/bin/bash
# test-panel-switch.sh - panel switching end-to-end tests (tmux).
#
# Verifies Tab cycles subscriptions -> resourcegroups -> resources -> main ->
# subscriptions, Shift+Tab (BTab) cycles in reverse, and rapid switching stays
# consistent. Every check is a hard assertion:
#   - status bar help text identifies the active panel
#   - frame color: green (\e[32m) on the active panel, white (\e[37m) on others
#   - main panel active: bold Summary tab + green frame
# Uses LAZYAZURE_DEMO=1 at 140x40.

source "$(dirname "$0")/tui-test-lib.sh"

echo ""
echo "=== Testing Panel Switching (DEMO=1, 140x40) ==="
echo "Session: $SESSION"

start_app 1 140 40

# assert_focus <panel> - status bar help text + frame colors (active green,
# all other panels white). Formerly warning-only checks are now FAILs.
assert_focus() {
  local panel=$1 help
  case "$panel" in
  subscriptions) help="Enter: Load RGs" ;;
  resourcegroups) help="Enter: Load Resources" ;;
  resources) help="Enter: View Details" ;;
  main) help="Tab: Back to List" ;;
  esac
  assert_status "$help" "$panel active (status bar: '$help')"
  assert_panel_active "$panel"
  local p
  for p in subscriptions resourcegroups resources main; do
    if [ "$p" != "$panel" ]; then
      assert_panel_inactive "$p"
    fi
  done
}

echo ""
echo "Test 1: Initial state - subscriptions panel"
assert_focus subscriptions

echo ""
echo "Test 2: Tab forward cycling (empty panels)"
send Tab
wait_for "Enter: Load Resources"
assert_focus resourcegroups

send Tab
wait_for "Enter: View Details"
assert_focus resources

send Tab
wait_for "Tab: Back to List"
assert_focus main

send Tab
wait_for "Enter: Load RGs"
assert_focus subscriptions

echo ""
echo "Test 3: Shift+Tab (Backtab) reverse cycling"
send BTab
wait_for "Tab: Back to List"
assert_focus main

send BTab
wait_for "Enter: View Details"
assert_focus resources

send BTab
wait_for "Enter: Load Resources"
assert_focus resourcegroups

send BTab
wait_for "Enter: Load RGs"
assert_focus subscriptions

echo ""
echo "Test 4: Rapid Tab switching (8x Tab = 2 full cycles -> subscriptions)"
# The starting status already says "Enter: Load RGs", so waiting on the status
# text would pass before any key is processed. Instead, wait for all 8 panel
# switches to be logged in the per-run debug log, then assert the final state.
n=$(grep -cE 'switchPanel: switched successfully' "$DEBUG_LOG" || true)
send_repeat Tab 8
wait_for_log 'switchPanel: switched successfully' $((n + 8))
assert_focus subscriptions

echo ""
echo "Test 5: Rapid Shift+Tab switching (8x BTab = 2 full reverse cycles)"
n=$(grep -cE 'switchPanelReverse: switched successfully' "$DEBUG_LOG" || true)
send_repeat BTab 8
wait_for_log 'switchPanelReverse: switched successfully' $((n + 8))
assert_focus subscriptions

echo ""
echo "Test 6: Enter flow loads data and moves focus"
# Enter on subscriptions loads RGs and focuses the RG panel.
send Enter
wait_for "rg-dev-analytics"
wait_for "RGs: 4"
assert_focus resourcegroups
assert_panel_names resourcegroups \
  "rg-dev-analytics" "rg-dev-networking" "rg-dev-storage" "rg-dev-web"

# Enter on resource groups loads resources and focuses the resources panel.
send Enter
wait_for "demo-rg-dev-analytics-kv"
wait_for "Resources: 3"
assert_focus resources

# Enter on a resource loads details and focuses the main panel.
send Enter
wait_for "Tab: Back to List"
assert_focus main
assert_contains "Name: demo-rg-dev-analytics-kv" "main panel shows selected resource details"

echo ""
check_debug_log
finish
