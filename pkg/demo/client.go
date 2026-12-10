package demo

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/matsest/lazyazure/pkg/domain"
	"github.com/matsest/lazyazure/pkg/gui"
)

// simulatedDelayEnabled controls whether demo clients sleep to mimic API
// latency. Enabled by default for a realistic demo experience; tests disable
// it via SetSimulatedDelay to keep the suite fast.
var simulatedDelayEnabled atomic.Bool

func init() {
	simulatedDelayEnabled.Store(true)
}

// SetSimulatedDelay enables or disables the artificial API latency in demo
// clients. Intended for tests that need deterministic, fast responses.
func SetSimulatedDelay(enabled bool) {
	simulatedDelayEnabled.Store(enabled)
}

// Client implements the same interface as azure.Client but returns demo data
type Client struct {
	data      *DemoData
	token     string
	startTime time.Time
	mode      string
}

// NewClient creates a new demo client with mock data (small dataset)
func NewClient() *Client {
	return &Client{
		data:      NewDemoData(),
		token:     "demo-token-for-demo-mode",
		startTime: time.Now(),
		mode:      "1",
	}
}

// NewClientWithMode creates a new demo client with specified mode
// Mode "1": Small dataset (2 subs, 4 RGs each, 2-4 resources each)
// Mode "2": Large dataset (10 subs, 15 RGs each, 15 resources each)
func NewClientWithMode(mode string) *Client {
	var data *DemoData
	if mode == "2" {
		data = NewLargeDemoData()
	} else {
		data = NewDemoData()
	}

	return &Client{
		data:      data,
		token:     "demo-token-for-demo-mode",
		startTime: time.Now(),
		mode:      mode,
	}
}

// GetUserInfo returns the demo user information
func (c *Client) GetUserInfo(ctx context.Context) (*domain.User, error) {
	// Simulate API delay
	if err := simulateDelay(ctx, 100, 200); err != nil {
		return nil, err
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
		return c.data.GetUser(), nil
	}
}

// VerifyAuthentication always succeeds in demo mode
func (c *Client) VerifyAuthentication(ctx context.Context) error {
	// Simulate authentication check
	if err := simulateDelay(ctx, 50, 100); err != nil {
		return err
	}

	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
		return nil
	}
}

// Credential returns a mock credential for demo mode
func (c *Client) Credential() azcore.TokenCredential {
	return &demoCredential{token: c.token}
}

// demoCredential implements azcore.TokenCredential for demo mode
type demoCredential struct {
	token string
}

// GetToken returns a mock access token
func (d *demoCredential) GetToken(ctx context.Context, options policy.TokenRequestOptions) (azcore.AccessToken, error) {
	return azcore.AccessToken{
		Token:     d.token,
		ExpiresOn: time.Now().Add(time.Hour),
	}, nil
}

// Factory methods to implement gui.AzureClientFactory

// NewSubscriptionsClient creates a subscriptions client
func (c *Client) NewSubscriptionsClient() (gui.SubscriptionsClient, error) {
	return NewDemoSubscriptionsClient(c.data), nil
}

// NewResourceGroupsClient creates a resource groups client for a subscription
func (c *Client) NewResourceGroupsClient(subscriptionID string) (gui.ResourceGroupsClient, error) {
	return NewDemoResourceGroupsClient(c, subscriptionID), nil
}

// NewResourcesClient creates a resources client for a subscription
func (c *Client) NewResourcesClient(subscriptionID string) (gui.ResourcesClient, error) {
	return NewDemoResourcesClient(c, subscriptionID), nil
}

// DemoSubscriptionsClient wraps demo data for subscriptions
type DemoSubscriptionsClient struct {
	data *DemoData
}

// NewDemoSubscriptionsClient creates a new demo subscriptions client
func NewDemoSubscriptionsClient(data *DemoData) *DemoSubscriptionsClient {
	return &DemoSubscriptionsClient{data: data}
}

// ListSubscriptions returns all demo subscriptions
func (c *DemoSubscriptionsClient) ListSubscriptions(ctx context.Context) ([]*domain.Subscription, error) {
	if err := simulateDelay(ctx, 150, 300); err != nil {
		return nil, err
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
		return c.data.GetSubscriptions(), nil
	}
}

// GetSubscription returns a specific demo subscription
func (c *DemoSubscriptionsClient) GetSubscription(ctx context.Context, subscriptionID string) (*domain.Subscription, error) {
	if err := simulateDelay(ctx, 100, 200); err != nil {
		return nil, err
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
		sub := c.data.GetSubscription(subscriptionID)
		if sub == nil {
			return nil, fmt.Errorf("subscription %s not found", subscriptionID)
		}
		return sub, nil
	}
}

// DemoResourceGroupsClient wraps demo data for resource groups
type DemoResourceGroupsClient struct {
	data           *DemoData
	subscriptionID string
}

// NewDemoResourceGroupsClient creates a new demo resource groups client
func NewDemoResourceGroupsClient(client *Client, subscriptionID string) *DemoResourceGroupsClient {
	return &DemoResourceGroupsClient{
		data:           client.data,
		subscriptionID: subscriptionID,
	}
}

// ListResourceGroups returns all demo resource groups for a subscription
func (c *DemoResourceGroupsClient) ListResourceGroups(ctx context.Context) ([]*domain.ResourceGroup, error) {
	if err := simulateDelay(ctx, 200, 400); err != nil {
		return nil, err
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
		rgs := c.data.GetResourceGroups(c.subscriptionID)
		if rgs == nil {
			return []*domain.ResourceGroup{}, nil
		}
		return rgs, nil
	}
}

// DemoResourcesClient wraps demo data for resources
type DemoResourcesClient struct {
	data           *DemoData
	subscriptionID string
}

// NewDemoResourcesClient creates a new demo resources client
func NewDemoResourcesClient(client *Client, subscriptionID string) *DemoResourcesClient {
	return &DemoResourcesClient{
		data:           client.data,
		subscriptionID: subscriptionID,
	}
}

// ListResourcesByResourceGroup returns all demo resources for a resource group
// Returns resources with basic info only (no properties) to simulate lazy loading
func (c *DemoResourcesClient) ListResourcesByResourceGroup(ctx context.Context, resourceGroupName string) ([]*domain.Resource, error) {
	if err := simulateDelay(ctx, 200, 500); err != nil {
		return nil, err
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
		resources := c.data.GetResources(resourceGroupName)
		if resources == nil {
			return []*domain.Resource{}, nil
		}

		// Create copies without properties to simulate list view behavior
		// Properties will be loaded when GetResource is called (on Enter press)
		var listResources []*domain.Resource
		for _, res := range resources {
			listRes := &domain.Resource{
				ID:             res.ID,
				Name:           res.Name,
				Type:           res.Type,
				Location:       res.Location,
				ResourceGroup:  res.ResourceGroup,
				SubscriptionID: res.SubscriptionID,
				Tags:           res.Tags,
				// Properties is nil - will be loaded on Enter
				CreatedTime: res.CreatedTime,
				ChangedTime: res.ChangedTime,
			}
			listResources = append(listResources, listRes)
		}

		return listResources, nil
	}
}

// GetResource returns a specific demo resource by ID
func (c *DemoResourcesClient) GetResource(ctx context.Context, resourceID string, resourceType string) (*domain.Resource, error) {
	if err := simulateDelay(ctx, 150, 350); err != nil {
		return nil, err
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
		resource := c.data.GetResource(resourceID)
		if resource == nil {
			return nil, fmt.Errorf("resource %s not found", resourceID)
		}
		return resource, nil
	}
}

// simulateDelay sleeps for a random duration between min and max milliseconds
// to simulate realistic API response times. No-op when disabled via
// SetSimulatedDelay (used by tests). The sleep is cancelled when ctx is done,
// so navigating away does not leave demo calls blocked on a timer.
func simulateDelay(ctx context.Context, minMs, maxMs int) error {
	if !simulatedDelayEnabled.Load() {
		return nil
	}
	duration := time.Duration(minMs+(maxMs-minMs)/2) * time.Millisecond
	timer := time.NewTimer(duration)
	defer timer.Stop()

	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Ensure interface compatibility with azure.Client
// These type assertions will fail at compile time if interfaces don't match
var (
	// Note: These variables are used for compile-time interface verification
	// They won't be instantiated, just checked by the compiler
	_ interface {
		GetUserInfo(ctx context.Context) (*domain.User, error)
		VerifyAuthentication(ctx context.Context) error
		Credential() azcore.TokenCredential
	} = (*Client)(nil)

	_ interface {
		ListSubscriptions(ctx context.Context) ([]*domain.Subscription, error)
	} = (*DemoSubscriptionsClient)(nil)

	_ interface {
		ListResourceGroups(ctx context.Context) ([]*domain.ResourceGroup, error)
	} = (*DemoResourceGroupsClient)(nil)

	_ interface {
		ListResourcesByResourceGroup(ctx context.Context, resourceGroupName string) ([]*domain.Resource, error)
		GetResource(ctx context.Context, resourceID string, resourceType string) (*domain.Resource, error)
	} = (*DemoResourcesClient)(nil)
)
