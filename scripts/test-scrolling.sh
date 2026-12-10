#!/bin/bash
# test-scrolling.sh - list panel scrolling end-to-end tests (tmux).
#
# Uses LAZYAZURE_DEMO=2 (15 subscriptions, 20 RGs per sub, 15 resources per RG)
# at 140x30 so every list panel is smaller than its data and must scroll.
#
# All assertions are concrete: exact visible item names computed from the
# sorted demo data and the panel geometry, plus the selected item (blue
# highlight). PageDown/PageUp expectations follow the implementation:
# page stride = panel INNER height - 1 (frame rows excluded, cursor row kept),
# and the last page is reachable (max origin = count - inner height).
#
# Sorted DEMO=2 subscriptions (case-insensitive):
#   0 Demo-Tenant          1 Dev-East             2 Dev-West
#   3 Development-Experimental  4 Pre-Production  5 Prod-Central
#   6 Prod-East            7 Prod-West            8 Production-APAC
#   9 Production-UK       10 QA-Environment      11 Sandbox
#  12 Staging             13 Testing             14 Training
#
# RGs for Demo-Tenant (prefix "demo"), sorted: ai-ml-20, analytics-04,
# api-gateways-17, backup-12, caching-19, compute-06, containers-10,
# databases-03, devtools-13, frontend-16, identity-09, integration-11,
# message-queues-18, monitoring-08, networking-01, security-07,
# shared-services-14, storage-05, web-apps-02, workloads-15.
#
# Resources for rg-demo-ai-ml-20, sorted by name (prefix demo-ai-ml-20-):
#   acr-12, ai-14, aks-11, app-09, db-04, evh-15, kv-03, law-13, lb-07,
#   nsg-06, pip-08, plan-10, sa-02, vm-01, vnet-05.

source "$(dirname "$0")/tui-test-lib.sh"

echo ""
echo "=== Testing List Panel Scrolling (DEMO=2, ${TUI_WIDTH}x${TUI_HEIGHT}) ==="
echo "Session: $SESSION"

start_app 2 140 30

# --- Subscriptions panel -----------------------------------------------------
# At 140x30 the subscriptions panel shows 3 items (inner height 3, outer 5).

echo ""
echo "Test 1: Initial state"
assert_panel_names subscriptions "Demo-Tenant" "Dev-East" "Dev-West"
assert_selected subscriptions "Demo-Tenant"
assert_panel_active subscriptions

echo ""
echo "Test 2: Scroll down past the panel height (10x Down)"
send_repeat Down 10
wait_for_selected subscriptions "QA-Environment"
# Cursor at index 10 (QA-Environment): origin 8, cursor row 2 -> window 8..10.
assert_panel_names subscriptions "Production-APAC" "Production-UK" "QA-Environment"
assert_selected subscriptions "QA-Environment"
assert_panel_not_contains subscriptions "Demo-Tenant" "first subscription scrolled out of view"

echo ""
echo "Test 3: Scroll to the very bottom and clamp (4x Down, then 2 extra)"
send_repeat Down 4
wait_for_selected subscriptions "Training"
assert_panel_names subscriptions "Staging" "Testing" "Training"
assert_selected subscriptions "Training"
# Extra Down presses at the bottom must not move the selection. Prove it
# deterministically: after 2 extra Downs, one Up must land on Testing (index
# 13). If the extra Downs had moved past the last item, Up would land lower
# and the wait would time out.
send_repeat Down 2
send Up
wait_for_selected subscriptions "Testing"
send Down
wait_for_selected subscriptions "Training"
assert_panel_names subscriptions "Staging" "Testing" "Training"
assert_selected subscriptions "Training"

echo ""
echo "Test 4: Scroll back to the exact initial top (14x Up)"
send_repeat Up 14
wait_for_selected subscriptions "Demo-Tenant"
assert_panel_names subscriptions "Demo-Tenant" "Dev-East" "Dev-West"
assert_selected subscriptions "Demo-Tenant"

echo ""
echo "Test 5: PageDown / PageUp (page stride = inner height - 1 = 2)"
send NPage
wait_for_selected subscriptions "Dev-West"
# origin 0 -> 2, cursor row 0 kept -> window 2..4, selection index 2.
assert_panel_names subscriptions "Dev-West" "Development-Experimental" "Pre-Production"
assert_selected subscriptions "Dev-West"

send NPage
wait_for_selected subscriptions "Pre-Production"
# origin 2 -> 4 -> window 4..6, selection index 4.
assert_panel_names subscriptions "Pre-Production" "Prod-Central" "Prod-East"
assert_selected subscriptions "Pre-Production"

send PPage
wait_for_selected subscriptions "Dev-West"
# origin 4 -> 2 -> window 2..4 again.
assert_panel_names subscriptions "Dev-West" "Development-Experimental" "Pre-Production"
assert_selected subscriptions "Dev-West"

send PPage
wait_for_selected subscriptions "Demo-Tenant"
# origin 2 -> 0 -> exact initial window.
assert_panel_names subscriptions "Demo-Tenant" "Dev-East" "Dev-West"
assert_selected subscriptions "Demo-Tenant"

# --- Resource Groups panel ---------------------------------------------------
# Enter on Demo-Tenant loads its 20 RGs; panel shows 5 items (outer height 7).

echo ""
echo "Test 6: Load resource groups (Enter flow)"
send Enter
wait_for "rg-demo-ai-ml-20"
wait_for "RGs: 20"
assert_panel_active resourcegroups
assert_panel_names resourcegroups \
  "rg-demo-ai-ml-20" "rg-demo-analytics-04" "rg-demo-api-gateways-17" \
  "rg-demo-backup-12" "rg-demo-caching-19"
assert_selected resourcegroups "rg-demo-ai-ml-20"

echo ""
echo "Test 7: RG panel scrolling (15x Down, 15x Up)"
send_repeat Down 15
wait_for_selected resourcegroups "rg-demo-security-07"
# Cursor index 15: origin 11, cursor row 4 -> window 11..15.
assert_panel_names resourcegroups \
  "rg-demo-integration-11" "rg-demo-message-queues-18" "rg-demo-monitoring-08" \
  "rg-demo-networking-01" "rg-demo-security-07"
assert_selected resourcegroups "rg-demo-security-07"
assert_panel_not_contains resourcegroups "rg-demo-ai-ml-20" "first RG scrolled out of view"

send_repeat Up 15
wait_for_selected resourcegroups "rg-demo-ai-ml-20"
assert_panel_names resourcegroups \
  "rg-demo-ai-ml-20" "rg-demo-analytics-04" "rg-demo-api-gateways-17" \
  "rg-demo-backup-12" "rg-demo-caching-19"
assert_selected resourcegroups "rg-demo-ai-ml-20"

echo ""
echo "Test 8: RG panel PageDown / PageUp"
send NPage
wait_for_selected resourcegroups "rg-demo-caching-19"
# stride = inner height - 1 = 4 -> origin 0 -> 4; window 4..8.
assert_panel_names resourcegroups \
  "rg-demo-caching-19" "rg-demo-compute-06" "rg-demo-containers-10" \
  "rg-demo-databases-03" "rg-demo-devtools-13"
assert_selected resourcegroups "rg-demo-caching-19"

send PPage
wait_for_selected resourcegroups "rg-demo-ai-ml-20"
assert_panel_names resourcegroups \
  "rg-demo-ai-ml-20" "rg-demo-analytics-04" "rg-demo-api-gateways-17" \
  "rg-demo-backup-12" "rg-demo-caching-19"
assert_selected resourcegroups "rg-demo-ai-ml-20"

# --- Resources panel ---------------------------------------------------------
# Enter on rg-demo-ai-ml-20 loads its 15 resources; panel shows 9 items
# (outer height 11).

echo ""
echo "Test 9: Load resources (Enter flow)"
send Enter
wait_for "demo-ai-ml-20-acr-12"
wait_for "Resources: 15"
assert_panel_active resources
assert_panel_names resources \
  "demo-ai-ml-20-acr-12" "demo-ai-ml-20-ai-14" "demo-ai-ml-20-aks-11" \
  "demo-ai-ml-20-app-09" "demo-ai-ml-20-db-04" "demo-ai-ml-20-evh-15" \
  "demo-ai-ml-20-kv-03" "demo-ai-ml-20-law-13" "demo-ai-ml-20-lb-07"
assert_selected resources "demo-ai-ml-20-acr-12"

echo ""
echo "Test 10: Resources panel scrolling (12x Down, 12x Up)"
send_repeat Down 12
wait_for_selected resources "demo-ai-ml-20-sa-02"
# Cursor index 12: origin 4, cursor row 8 -> window 4..12.
assert_panel_names resources \
  "demo-ai-ml-20-db-04" "demo-ai-ml-20-evh-15" "demo-ai-ml-20-kv-03" \
  "demo-ai-ml-20-law-13" "demo-ai-ml-20-lb-07" "demo-ai-ml-20-nsg-06" \
  "demo-ai-ml-20-pip-08" "demo-ai-ml-20-plan-10" "demo-ai-ml-20-sa-02"
assert_selected resources "demo-ai-ml-20-sa-02"
assert_panel_not_contains resources "demo-ai-ml-20-acr-12" "first resource scrolled out of view"

send_repeat Up 12
wait_for_selected resources "demo-ai-ml-20-acr-12"
assert_selected resources "demo-ai-ml-20-acr-12"
assert_panel_contains resources "demo-ai-ml-20-lb-07" "initial resources window restored"

echo ""
echo "Test 11: Resources panel PageDown / PageUp"
send NPage
wait_for_selected resources "demo-ai-ml-20-kv-03"
# stride 8 -> origin 8, clamped to count - inner height = 15 - 9 = 6;
# window 6..14 (last page fully reachable).
assert_panel_names resources \
  "demo-ai-ml-20-kv-03" "demo-ai-ml-20-law-13" \
  "demo-ai-ml-20-lb-07" "demo-ai-ml-20-nsg-06" \
  "demo-ai-ml-20-pip-08" "demo-ai-ml-20-plan-10" \
  "demo-ai-ml-20-sa-02" "demo-ai-ml-20-vm-01" "demo-ai-ml-20-vnet-05"
assert_selected resources "demo-ai-ml-20-kv-03"

send PPage
wait_for_selected resources "demo-ai-ml-20-acr-12"
assert_selected resources "demo-ai-ml-20-acr-12"
assert_panel_contains resources "demo-ai-ml-20-ai-14" "back at initial resources window"

echo ""
check_debug_log
finish
