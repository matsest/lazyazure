package gui

import (
	"testing"

	"github.com/matsest/lazyazure/pkg/domain"
)

func TestVersionNeedsUpdate(t *testing.T) {
	tests := []struct {
		name        string
		currentVer  string
		latestVer   string
		needsUpdate bool
	}{
		{
			name:        "same version",
			currentVer:  "v1.0.0",
			latestVer:   "v1.0.0",
			needsUpdate: false,
		},
		{
			name:        "older version",
			currentVer:  "v1.0.0",
			latestVer:   "v1.1.0",
			needsUpdate: true,
		},
		{
			name:        "dev version",
			currentVer:  "dev",
			latestVer:   "v1.0.0",
			needsUpdate: false,
		},
		{
			name:        "empty latest",
			currentVer:  "v1.0.0",
			latestVer:   "",
			needsUpdate: false,
		},
		// Bug fix test cases: version comparison should normalize "v" prefix
		{
			name:        "same version without v prefix in current",
			currentVer:  "0.2.2",
			latestVer:   "v0.2.2",
			needsUpdate: false, // This was the bug - it returned true before the fix
		},
		{
			name:        "same version without v prefix in latest",
			currentVer:  "v0.2.2",
			latestVer:   "0.2.2",
			needsUpdate: false,
		},
		{
			name:        "different versions without v prefix in current",
			currentVer:  "0.2.2",
			latestVer:   "v0.2.3",
			needsUpdate: true,
		},
		{
			name:        "both versions without v prefix",
			currentVer:  "0.2.2",
			latestVer:   "0.2.2",
			needsUpdate: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gui := &Gui{
				versionInfo: VersionInfo{
					Version: tt.currentVer,
					Commit:  "abc123",
				},
				latestVersion: tt.latestVer,
			}

			result := gui.versionNeedsUpdate()
			if result != tt.needsUpdate {
				t.Errorf("versionNeedsUpdate() = %v, want %v", result, tt.needsUpdate)
			}
		})
	}
}

func TestIsDevelopmentBuild(t *testing.T) {
	tests := []struct {
		name       string
		version    string
		isDevBuild bool
	}{
		{
			name:       "plain dev",
			version:    "dev",
			isDevBuild: true,
		},
		{
			name:       "clean release tag",
			version:    "v1.0.0",
			isDevBuild: false,
		},
		{
			name:       "dirty working tree",
			version:    "v0.2.1-dirty",
			isDevBuild: true,
		},
		{
			name:       "ahead of tag with hash",
			version:    "v0.2.1-2-gc15ffdf",
			isDevBuild: true,
		},
		{
			name:       "ahead of tag with dirty",
			version:    "v0.2.1-2-gc15ffdf-dirty",
			isDevBuild: true,
		},

		{
			name:       "unknown commit",
			version:    "unknown",
			isDevBuild: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gui := &Gui{
				versionInfo: VersionInfo{
					Version: tt.version,
					Commit:  "abc123",
				},
			}

			result := gui.isDevelopmentBuild()
			if result != tt.isDevBuild {
				t.Errorf("isDevelopmentBuild() for version %q = %v, want %v",
					tt.version, result, tt.isDevBuild)
			}
		})
	}
}

// TestSubscriptionSorting verifies subscriptions are sorted alphabetically (case-insensitive)
func TestSubscriptionSorting(t *testing.T) {
	tests := []struct {
		name     string
		input    []*domain.Subscription
		expected []string
	}{
		{
			name: "basic alphabetical sorting",
			input: []*domain.Subscription{
				{Name: "Prod-West"},
				{Name: "Prod-East"},
				{Name: "Staging"},
			},
			expected: []string{"Prod-East", "Prod-West", "Staging"},
		},
		{
			name: "case-insensitive sorting",
			input: []*domain.Subscription{
				{Name: "prod-west"},
				{Name: "Prod-East"},
				{Name: "STAGING"},
			},
			expected: []string{"Prod-East", "prod-west", "STAGING"},
		},
		{
			name: "mixed case same base",
			input: []*domain.Subscription{
				{Name: "Apple"},
				{Name: "banana"},
				{Name: "Cherry"},
				{Name: "apricot"},
			},
			expected: []string{"Apple", "apricot", "banana", "Cherry"},
		},
		{
			name: "single item",
			input: []*domain.Subscription{
				{Name: "OnlySub"},
			},
			expected: []string{"OnlySub"},
		},
		{
			name:     "empty list",
			input:    []*domain.Subscription{},
			expected: []string{},
		},
		{
			name: "already sorted",
			input: []*domain.Subscription{
				{Name: "A"},
				{Name: "B"},
				{Name: "C"},
			},
			expected: []string{"A", "B", "C"},
		},
		{
			name: "reverse sorted",
			input: []*domain.Subscription{
				{Name: "Z"},
				{Name: "Y"},
				{Name: "X"},
			},
			expected: []string{"X", "Y", "Z"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create a copy to sort
			subs := make([]*domain.Subscription, len(tt.input))
			copy(subs, tt.input)

			// Apply the same sorting logic as in loadSubscriptions
			sortSubscriptions(subs)

			// Verify the order
			if len(subs) != len(tt.expected) {
				t.Fatalf("Expected %d items, got %d", len(tt.expected), len(subs))
			}

			for i, sub := range subs {
				if sub.Name != tt.expected[i] {
					t.Errorf("Position %d: expected %q, got %q", i, tt.expected[i], sub.Name)
				}
			}
		})
	}
}

// TestResourceGroupSorting verifies resource groups are sorted alphabetically (case-insensitive)
func TestResourceGroupSorting(t *testing.T) {
	tests := []struct {
		name     string
		input    []*domain.ResourceGroup
		expected []string
	}{
		{
			name: "basic alphabetical sorting",
			input: []*domain.ResourceGroup{
				{Name: "rg-prod-web"},
				{Name: "rg-prod-storage"},
				{Name: "rg-prod-networking"},
			},
			expected: []string{"rg-prod-networking", "rg-prod-storage", "rg-prod-web"},
		},
		{
			name: "case-insensitive sorting",
			input: []*domain.ResourceGroup{
				{Name: "RG-Prod-Web"},
				{Name: "rg-prod-storage"},
				{Name: "RG-PROD-NETWORKING"},
			},
			expected: []string{"RG-PROD-NETWORKING", "rg-prod-storage", "RG-Prod-Web"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create a copy to sort
			rgs := make([]*domain.ResourceGroup, len(tt.input))
			copy(rgs, tt.input)

			// Apply the same sorting logic as in loadResourceGroups
			sortResourceGroups(rgs)

			// Verify the order
			if len(rgs) != len(tt.expected) {
				t.Fatalf("Expected %d items, got %d", len(tt.expected), len(rgs))
			}

			for i, rg := range rgs {
				if rg.Name != tt.expected[i] {
					t.Errorf("Position %d: expected %q, got %q", i, tt.expected[i], rg.Name)
				}
			}
		})
	}
}

// TestResourceSorting verifies resources are sorted alphabetically (case-insensitive)
func TestResourceSorting(t *testing.T) {
	tests := []struct {
		name     string
		input    []*domain.Resource
		expected []string
	}{
		{
			name: "basic alphabetical sorting",
			input: []*domain.Resource{
				{Name: "web-server-01"},
				{Name: "app-server-02"},
				{Name: "db-server-01"},
			},
			expected: []string{"app-server-02", "db-server-01", "web-server-01"},
		},
		{
			name: "case-insensitive sorting",
			input: []*domain.Resource{
				{Name: "Web-Server-01"},
				{Name: "app-server-02"},
				{Name: "DB-Server-01"},
			},
			expected: []string{"app-server-02", "DB-Server-01", "Web-Server-01"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create a copy to sort
			resources := make([]*domain.Resource, len(tt.input))
			copy(resources, tt.input)

			// Apply the same sorting logic as in loadResources
			sortResources(resources)

			// Verify the order
			if len(resources) != len(tt.expected) {
				t.Fatalf("Expected %d items, got %d", len(tt.expected), len(resources))
			}

			for i, res := range resources {
				if res.Name != tt.expected[i] {
					t.Errorf("Position %d: expected %q, got %q", i, tt.expected[i], res.Name)
				}
			}
		})
	}
}

func TestInnerPanelHeight(t *testing.T) {
	tests := map[int]int{0: 1, 1: 1, 2: 1, 3: 1, 4: 2, 5: 3, 40: 38}
	for height, want := range tests {
		if got := innerPanelHeight(height); got != want {
			t.Errorf("innerPanelHeight(%d) = %d, want %d", height, got, want)
		}
	}
}
