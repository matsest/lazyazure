#!/bin/bash
# test-search.sh - search/filter end-to-end tests (tmux).
#
# Verifies the list-panel search: activate with /, live filtering while
# typing, backspace, Escape cancels and clears the filter, Enter confirms
# and keeps the filter. Filtering matches the full display string (name +
# gray suffix), which the expected results below account for.
#
# Replaces the old fake "deadlock check" (tailing a shared debug log for
# "callback completed") with:
#   - check_debug_log on the PER-RUN log (fails only on panic/fatal/deadlock)
#   - a real liveness assertion: after search operations, navigation keys
#     must still move the selection (a hung event loop would time out).
#
# Uses LAZYAZURE_DEMO=1 at 140x40. RGs for the first subscription (sorted:
# Demo Development): rg-dev-analytics (eastus), rg-dev-networking
# (southeastasia), rg-dev-storage (westeurope), rg-dev-web (westus2).

source "$(dirname "$0")/tui-test-lib.sh"

echo ""
echo "=== Testing Search Functionality (DEMO=1, 140x40) ==="
echo "Session: $SESSION"

start_app 1 140 40

# Load resource groups and focus the RG panel via the Enter flow.
send Enter
wait_for "rg-dev-analytics"
wait_for "RGs: 4"

echo ""
echo "Test 1: Activate search with /"
send "/"
wait_for '/_'
assert_status '^ */_' "search prompt visible on bottom line"

echo ""
echo "Test 2: Live filtering while typing ('web' -> only rg-dev-web)"
send w e b
wait_for '/web_'
assert_panel_names resourcegroups "rg-dev-web"

echo ""
echo "Test 3: Backspace ('web' -> 'we' -> storage matches again via westeurope)"
send Bspace
wait_for '/we_'
assert_panel_names resourcegroups "rg-dev-storage" "rg-dev-web"

echo ""
echo "Test 4: Escape cancels search and clears the filter"
send Escape
wait_for "RGs: 4"
assert_not_contains "Filter:" "no filter indicator after cancel"
assert_panel_names resourcegroups \
  "rg-dev-analytics" "rg-dev-networking" "rg-dev-storage" "rg-dev-web"

echo ""
echo "Test 5: Enter confirms search and keeps the filter"
send "/"
wait_for '/_'
send w e b
wait_for '/web_'
send Enter
wait_for 'Filter: "web" \(1/4\)'
assert_panel_names resourcegroups "rg-dev-web"
assert_status 'Esc: Clear' "confirmed filter offers Esc: Clear"

echo ""
echo "Test 6: Escape after confirm clears the confirmed filter"
send Escape
wait_for "RGs: 4"
assert_panel_names resourcegroups \
  "rg-dev-analytics" "rg-dev-networking" "rg-dev-storage" "rg-dev-web"

echo ""
echo "Test 7: Liveness - navigation still works after search operations"
# If the search callbacks had deadlocked the event loop, these waits would
# time out and fail (the old suite had no liveness assertion at all).
send Down
wait_for_selected resourcegroups "rg-dev-networking"
assert_selected resourcegroups "rg-dev-networking"
send Up
wait_for_selected resourcegroups "rg-dev-analytics"
assert_selected resourcegroups "rg-dev-analytics"

echo ""
echo "Test 8: Search in the subscriptions panel"
send BTab # resourcegroups -> subscriptions
wait_for "Enter: Load RGs"
send "/"
wait_for '/_'
send p r o d
wait_for '/prod_'
assert_panel_names subscriptions "Demo Production"
send Enter
wait_for 'Filter: "prod" \(1/2\)'
assert_panel_names subscriptions "Demo Production"
send Escape
wait_for "Subs: 2"
assert_panel_names subscriptions "Demo Development" "Demo Production"

echo ""
check_debug_log
finish
