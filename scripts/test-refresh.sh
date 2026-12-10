#!/bin/bash
# test-refresh.sh - cursor preservation on 'r' refresh (tmux).
#
# The flagship refresh feature: pressing 'r' reloads the active panel's data
# and restores the cursor to the previously selected item instead of jumping
# back to the top. Refreshing one panel must not disturb the others.
#
# Part A (DEMO=1, 140x40): every list fits in its panel, so the selected item
# is asserted via its blue highlight (\e[44m) AND its exact row position in
# the panel before/after refresh, for each of the three list panels.
#
# Part B (DEMO=2, 140x30): refresh with a scrolled list. The selection is
# asserted via the main panel (which renders the selected subscription) and
# by checking the list did not reset to the top window.
#
# Synchronization: 'r' triggers an async reload. We wait for the per-run
# debug log's completion marker (written inside the final UI update), then
# for the loading indicator to clear from the status bar, then assert.

source "$(dirname "$0")/tui-test-lib.sh"

REFRESH_DONE='refresh: Completed panel-specific refresh'

echo ""
echo "=== Testing Refresh Cursor Preservation ==="
echo "Session: $SESSION"

# --- Part A: DEMO=1, highlight + row position assertions ---------------------

start_app 1 140 40

echo ""
echo "Test 1: Subscriptions panel refresh keeps selection and row"
assert_selected subscriptions "Demo Development"
send Down
wait_for_selected subscriptions "Demo Production"
row_before=$(selected_row subscriptions)
send r
wait_for_log "$REFRESH_DONE" 1
wait_for "Subs: 2" # loading indicator cleared
assert_selected subscriptions "Demo Production"
assert_selected_row subscriptions "$row_before" "subscriptions cursor at same row after refresh"
assert_panel_names subscriptions "Demo Development" "Demo Production"

echo ""
echo "Test 2: Resource Groups panel refresh keeps selection and row"
send Enter
wait_for "rg-prod-analytics"
wait_for "RGs: 4"
send_repeat Down 2
wait_for_selected resourcegroups "rg-prod-storage"
row_before=$(selected_row resourcegroups)
subs_row_before=$(selected_row subscriptions)
send r
wait_for_log "$REFRESH_DONE" 2
wait_for "RGs: 4"
assert_selected resourcegroups "rg-prod-storage"
assert_selected_row resourcegroups "$row_before" "RG cursor at same row after refresh"
assert_panel_names resourcegroups \
  "rg-prod-analytics" "rg-prod-networking" "rg-prod-storage" "rg-prod-web"

echo ""
echo "Test 3: RG refresh does not reset the subscriptions cursor"
assert_selected subscriptions "Demo Production"
assert_selected_row subscriptions "$subs_row_before" "subscriptions cursor untouched by RG refresh"

echo ""
echo "Test 4: Resources panel refresh keeps selection and row"
send Enter
wait_for "demo-rg-prod-storage-kv"
wait_for "Resources: 2"
send Down
wait_for_selected resources "demorg-prod-storagestorage"
row_before=$(selected_row resources)
rg_row_before=$(selected_row resourcegroups)
send r
wait_for_log "$REFRESH_DONE" 3
wait_for "Resources: 2"
assert_selected resources "demorg-prod-storagestorage"
assert_selected_row resources "$row_before" "resource cursor at same row after refresh"
assert_selected resourcegroups "rg-prod-storage"
assert_selected_row resourcegroups "$rg_row_before" "RG cursor untouched by resources refresh"

# --- Part B: DEMO=2, refresh with a scrolled subscriptions list --------------

echo ""
echo "Test 5: Refresh of a scrolled list preserves the selection (DEMO=2)"
stop_app
start_app 2 140 30
send_repeat Down 10
wait_for_selected subscriptions "QA-Environment"
send r
wait_for_log "$REFRESH_DONE" 1
wait_for "Subs: 15"
# The main panel renders the selected subscription: if refresh had reset the
# selection to the first item, it would show Demo-Tenant instead.
assert_contains "Name: QA-Environment" "selection preserved after scrolled refresh (main panel)"
assert_panel_not_contains subscriptions "Demo-Tenant" "scrolled list not reset to top by refresh"

echo ""
check_debug_log
finish
