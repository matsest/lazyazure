package azure

// Hermetic tests for the SDK-facing logic. These run by default (no network,
// no Azure credentials): a fake policy.Transporter returns canned HTTP
// responses and a fake azcore.TokenCredential supplies a static token.
// The wrapper structs are constructed directly (tests live in package azure),
// so no production seams are required.

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/arm"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/resources/armresources"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/resources/armsubscriptions"
	"github.com/golang-jwt/jwt/v5"
)

const hermeticSubID = "00000000-0000-0000-0000-000000000000"

// fakeCredential implements azcore.TokenCredential without any network I/O.
type fakeCredential struct {
	token string
	err   error
}

func (c *fakeCredential) GetToken(ctx context.Context, opts policy.TokenRequestOptions) (azcore.AccessToken, error) {
	if c.err != nil {
		return azcore.AccessToken{}, c.err
	}
	return azcore.AccessToken{Token: c.token, ExpiresOn: time.Now().Add(time.Hour)}, nil
}

// fakeTransport implements policy.Transporter with a canned-response handler.
type fakeTransport struct {
	handler func(*http.Request) (*http.Response, error)
	calls   atomic.Int64
}

func (f *fakeTransport) Do(req *http.Request) (*http.Response, error) {
	// Mimic net/http: fail before sending if the context is already done.
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	f.calls.Add(1)
	return f.handler(req)
}

// staticTransport returns the same response for every request.
func staticTransport(status int, body string) *fakeTransport {
	return &fakeTransport{handler: func(req *http.Request) (*http.Response, error) {
		return jsonResponse(req, status, body), nil
	}}
}

func jsonResponse(req *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}
}

func newTestArmOptions(tr policy.Transporter) *arm.ClientOptions {
	opts := &arm.ClientOptions{}
	opts.Transport = tr
	opts.Retry.MaxRetries = -1 // disable retries so error tests are fast and deterministic
	opts.DisableRPRegistration = true
	return opts
}

func newHermeticSubscriptionsClient(t *testing.T, tr policy.Transporter) *SubscriptionsClient {
	t.Helper()
	c, err := armsubscriptions.NewClient(&fakeCredential{token: "fake-token"}, newTestArmOptions(tr))
	if err != nil {
		t.Fatalf("create subscriptions client: %v", err)
	}
	return &SubscriptionsClient{client: c}
}

func newHermeticResourceGroupsClient(t *testing.T, tr policy.Transporter) *ResourceGroupsClient {
	t.Helper()
	c, err := armresources.NewResourceGroupsClient(hermeticSubID, &fakeCredential{token: "fake-token"}, newTestArmOptions(tr))
	if err != nil {
		t.Fatalf("create resource groups client: %v", err)
	}
	return &ResourceGroupsClient{client: c, subscriptionID: hermeticSubID}
}

func newHermeticResourcesClient(t *testing.T, tr policy.Transporter) *ResourcesClient {
	t.Helper()
	c, err := armresources.NewClient(hermeticSubID, &fakeCredential{token: "fake-token"}, newTestArmOptions(tr))
	if err != nil {
		t.Fatalf("create resources client: %v", err)
	}
	return &ResourcesClient{client: c, subscriptionID: hermeticSubID}
}

func newHermeticProvidersClient(t *testing.T, tr policy.Transporter) *APIVersionCache {
	t.Helper()
	c, err := armresources.NewProvidersClient(hermeticSubID, &fakeCredential{token: "fake-token"}, newTestArmOptions(tr))
	if err != nil {
		t.Fatalf("create providers client: %v", err)
	}
	return &APIVersionCache{client: c, subscriptionID: hermeticSubID}
}

// --- Subscriptions ---

func TestListSubscriptionsHermeticSuccess(t *testing.T) {
	body := `{"value":[
		{"id":"/subscriptions/sub-1","subscriptionId":"sub-1","displayName":"Sub One","state":"Enabled","tenantId":"tenant-1"},
		{"id":"/subscriptions/sub-2","subscriptionId":"sub-2","displayName":"Sub Two","state":"PastDue","tenantId":"tenant-2"}
	]}`
	tr := staticTransport(http.StatusOK, body)
	c := newHermeticSubscriptionsClient(t, tr)

	subs, err := c.ListSubscriptions(context.Background())
	if err != nil {
		t.Fatalf("ListSubscriptions: %v", err)
	}
	if len(subs) != 2 {
		t.Fatalf("got %d subscriptions, want 2", len(subs))
	}
	if subs[0].ID != "sub-1" || subs[0].Name != "Sub One" || subs[0].State != "Enabled" || subs[0].TenantID != "tenant-1" {
		t.Errorf("unexpected first subscription: %+v", subs[0])
	}
	if subs[1].State != "PastDue" {
		t.Errorf("second subscription state = %q, want PastDue", subs[1].State)
	}
	if got := tr.calls.Load(); got != 1 {
		t.Errorf("made %d HTTP calls, want 1", got)
	}
}

func TestListSubscriptionsHermeticPagination(t *testing.T) {
	tr := &fakeTransport{handler: func(req *http.Request) (*http.Response, error) {
		if strings.Contains(req.URL.RawQuery, "page=2") {
			return jsonResponse(req, http.StatusOK, `{"value":[
				{"subscriptionId":"sub-2","displayName":"Sub Two","state":"Enabled"},
				{"subscriptionId":"sub-3","displayName":"Sub Three","state":"Enabled"}
			]}`), nil
		}
		return jsonResponse(req, http.StatusOK, `{"value":[
			{"subscriptionId":"sub-1","displayName":"Sub One","state":"Enabled"}
		],"nextLink":"https://management.azure.com/subscriptions?api-version=2022-12-01&page=2"}`), nil
	}}
	c := newHermeticSubscriptionsClient(t, tr)

	subs, err := c.ListSubscriptions(context.Background())
	if err != nil {
		t.Fatalf("ListSubscriptions: %v", err)
	}
	if len(subs) != 3 {
		t.Fatalf("got %d subscriptions, want 3 (pagination via nextLink)", len(subs))
	}
	if got := tr.calls.Load(); got != 2 {
		t.Errorf("made %d HTTP calls, want 2", got)
	}
}

func TestGetSubscriptionHermeticSuccess(t *testing.T) {
	body := `{"id":"/subscriptions/sub-1","subscriptionId":"sub-1","displayName":"Sub One","state":"Enabled","tenantId":"tenant-1"}`
	tr := staticTransport(http.StatusOK, body)
	c := newHermeticSubscriptionsClient(t, tr)

	sub, err := c.GetSubscription(context.Background(), "sub-1")
	if err != nil {
		t.Fatalf("GetSubscription: %v", err)
	}
	if sub.ID != "sub-1" || sub.Name != "Sub One" || sub.State != "Enabled" || sub.TenantID != "tenant-1" {
		t.Errorf("unexpected subscription: %+v", sub)
	}
}

func TestGetSubscriptionHermeticNotFound(t *testing.T) {
	tr := staticTransport(http.StatusNotFound, `{"error":{"code":"SubscriptionNotFound","message":"not found"}}`)
	c := newHermeticSubscriptionsClient(t, tr)

	_, err := c.GetSubscription(context.Background(), "missing-sub")
	if err == nil {
		t.Fatal("expected error for 404 response")
	}
	var respErr *azcore.ResponseError
	if !errors.As(err, &respErr) || respErr.StatusCode != http.StatusNotFound {
		t.Errorf("expected azcore.ResponseError with status 404, got: %v", err)
	}
}

// --- Resource groups ---

func TestListResourceGroupsHermeticSuccess(t *testing.T) {
	body := `{"value":[
		{"id":"/subscriptions/sub/resourceGroups/rg-one","name":"rg-one","location":"westeurope",
		 "tags":{"env":"prod"},"properties":{"provisioningState":"Succeeded"}},
		{"id":"/subscriptions/sub/resourceGroups/rg-two","name":"rg-two","location":"northeurope",
		 "properties":{"provisioningState":"Succeeded"}}
	]}`
	tr := staticTransport(http.StatusOK, body)
	c := newHermeticResourceGroupsClient(t, tr)

	rgs, err := c.ListResourceGroups(context.Background())
	if err != nil {
		t.Fatalf("ListResourceGroups: %v", err)
	}
	if len(rgs) != 2 {
		t.Fatalf("got %d resource groups, want 2", len(rgs))
	}
	rg := rgs[0]
	if rg.Name != "rg-one" || rg.Location != "westeurope" || rg.ProvisioningState != "Succeeded" {
		t.Errorf("unexpected resource group: %+v", rg)
	}
	if rg.Tags["env"] != "prod" {
		t.Errorf("tags not converted: %+v", rg.Tags)
	}
	if rg.SubscriptionID != hermeticSubID {
		t.Errorf("SubscriptionID = %q, want %q", rg.SubscriptionID, hermeticSubID)
	}
}

func TestListResourceGroupsHermeticPagination(t *testing.T) {
	tr := &fakeTransport{handler: func(req *http.Request) (*http.Response, error) {
		if strings.Contains(req.URL.RawQuery, "page=2") {
			return jsonResponse(req, http.StatusOK, `{"value":[
				{"name":"rg-two","location":"northeurope","properties":{"provisioningState":"Succeeded"}}
			]}`), nil
		}
		return jsonResponse(req, http.StatusOK, `{"value":[
			{"name":"rg-one","location":"westeurope","properties":{"provisioningState":"Succeeded"}}
		],"nextLink":"https://management.azure.com/subscriptions/x/resourcegroups?api-version=2021-04-01&page=2"}`), nil
	}}
	c := newHermeticResourceGroupsClient(t, tr)

	rgs, err := c.ListResourceGroups(context.Background())
	if err != nil {
		t.Fatalf("ListResourceGroups: %v", err)
	}
	if len(rgs) != 2 {
		t.Fatalf("got %d resource groups, want 2 (pagination via nextLink)", len(rgs))
	}
	if got := tr.calls.Load(); got != 2 {
		t.Errorf("made %d HTTP calls, want 2", got)
	}
}

// --- Resources ---

func TestListResourcesHermeticSuccess(t *testing.T) {
	body := `{"value":[
		{"id":"/subscriptions/sub/resourceGroups/myRG/providers/Microsoft.Compute/virtualMachines/vm-1",
		 "name":"vm-1","type":"Microsoft.Compute/virtualMachines","location":"westeurope",
		 "tags":{"env":"dev"},"createdTime":"2024-01-01T10:00:00Z","changedTime":"2024-02-01T10:00:00Z",
		 "properties":{"vmSize":"Standard_DS1_v2"}}
	]}`
	var gotFilter, gotExpand string
	tr := &fakeTransport{handler: func(req *http.Request) (*http.Response, error) {
		gotFilter = req.URL.Query().Get("$filter")
		gotExpand = req.URL.Query().Get("$expand")
		return jsonResponse(req, http.StatusOK, body), nil
	}}
	c := newHermeticResourcesClient(t, tr)

	resources, err := c.ListResourcesByResourceGroup(context.Background(), "myRG")
	if err != nil {
		t.Fatalf("ListResourcesByResourceGroup: %v", err)
	}
	if len(resources) != 1 {
		t.Fatalf("got %d resources, want 1", len(resources))
	}
	res := resources[0]
	if res.Name != "vm-1" || res.Type != "Microsoft.Compute/virtualMachines" || res.Location != "westeurope" {
		t.Errorf("unexpected resource: %+v", res)
	}
	if res.ResourceGroup != "myRG" || res.SubscriptionID != hermeticSubID {
		t.Errorf("resource group/subscription not propagated: %+v", res)
	}
	if res.CreatedTime != "2024-01-01T10:00:00Z" || res.ChangedTime != "2024-02-01T10:00:00Z" {
		t.Errorf("created/changed times not formatted: %q / %q", res.CreatedTime, res.ChangedTime)
	}
	if res.Properties["vmSize"] != "Standard_DS1_v2" {
		t.Errorf("properties not extracted: %+v", res.Properties)
	}
	if res.Tags["env"] != "dev" {
		t.Errorf("tags not converted: %+v", res.Tags)
	}
	if gotFilter != "resourceGroup eq 'myRG'" {
		t.Errorf("$filter = %q, want resourceGroup eq 'myRG'", gotFilter)
	}
	if gotExpand != "createdTime,changedTime,provisioningState" {
		t.Errorf("$expand = %q, want createdTime,changedTime,provisioningState", gotExpand)
	}
}

func TestListResourcesHermeticPagination(t *testing.T) {
	tr := &fakeTransport{handler: func(req *http.Request) (*http.Response, error) {
		if strings.Contains(req.URL.RawQuery, "page=2") {
			return jsonResponse(req, http.StatusOK, `{"value":[{"name":"res-2","type":"Microsoft.Storage/storageAccounts"}]}`), nil
		}
		return jsonResponse(req, http.StatusOK, `{"value":[{"name":"res-1","type":"Microsoft.Storage/storageAccounts"}],
			"nextLink":"https://management.azure.com/subscriptions/x/resources?api-version=2021-04-01&page=2"}`), nil
	}}
	c := newHermeticResourcesClient(t, tr)

	resources, err := c.ListResourcesByResourceGroup(context.Background(), "myRG")
	if err != nil {
		t.Fatalf("ListResourcesByResourceGroup: %v", err)
	}
	if len(resources) != 2 {
		t.Fatalf("got %d resources, want 2 (pagination via nextLink)", len(resources))
	}
	if got := tr.calls.Load(); got != 2 {
		t.Errorf("made %d HTTP calls, want 2", got)
	}
}

func TestGetResourceHermeticSuccess(t *testing.T) {
	// Curated resource type: API version comes from the embedded cache,
	// so no provider lookup HTTP call may happen.
	resourceID := "/subscriptions/" + hermeticSubID + "/resourceGroups/myRG/providers/Microsoft.Compute/virtualMachines/vm-1"
	body := `{"id":"` + resourceID + `","name":"vm-1","type":"Microsoft.Compute/virtualMachines",
		"location":"westeurope","properties":{"hardwareProfile":{"vmSize":"Standard_DS1_v2"}}}`
	var gotAPIVersion string
	tr := &fakeTransport{handler: func(req *http.Request) (*http.Response, error) {
		if !strings.Contains(req.URL.Path, "/virtualMachines/vm-1") {
			t.Errorf("unexpected HTTP call (curated type should not fetch provider): %s", req.URL.Path)
		}
		gotAPIVersion = req.URL.Query().Get("api-version")
		return jsonResponse(req, http.StatusOK, body), nil
	}}
	c := newHermeticResourcesClient(t, tr)
	c.apiVersionCache = newHermeticProvidersClient(t, tr)

	res, err := c.GetResource(context.Background(), resourceID, "Microsoft.Compute/virtualMachines")
	if err != nil {
		t.Fatalf("GetResource: %v", err)
	}
	if res.Name != "vm-1" || res.ResourceGroup != "myRG" || res.SubscriptionID != hermeticSubID {
		t.Errorf("unexpected resource: %+v", res)
	}
	nested, ok := res.Properties["hardwareProfile"].(map[string]interface{})
	if !ok || nested["vmSize"] != "Standard_DS1_v2" {
		t.Errorf("nested properties not extracted: %+v", res.Properties)
	}
	globalAPICacheMux.RLock()
	wantVersion := globalAPICache["microsoft.compute/virtualmachines"][0]
	globalAPICacheMux.RUnlock()
	if gotAPIVersion != wantVersion {
		t.Errorf("api-version = %q, want curated version %q", gotAPIVersion, wantVersion)
	}
}

func TestGetResourceHermeticAPIVersionFallback(t *testing.T) {
	// Unknown resource type + provider lookup fails → falls back to the
	// default API version and still fetches the resource.
	resourceID := "/subscriptions/" + hermeticSubID + "/resourceGroups/myRG/providers/Microsoft.HermeticMissing/widgets/w-1"
	tr := &fakeTransport{handler: func(req *http.Request) (*http.Response, error) {
		if strings.Contains(req.URL.Path, "/providers/Microsoft.HermeticMissing") && !strings.Contains(req.URL.Path, "/widgets/") {
			return jsonResponse(req, http.StatusNotFound, `{"error":{"code":"ProviderNotFound","message":"no provider"}}`), nil
		}
		if got := req.URL.Query().Get("api-version"); got != "2024-03-01" {
			t.Errorf("api-version = %q, want fallback 2024-03-01", got)
		}
		return jsonResponse(req, http.StatusOK, `{"id":"`+resourceID+`","name":"w-1","type":"Microsoft.HermeticMissing/widgets"}`), nil
	}}
	c := newHermeticResourcesClient(t, tr)
	c.apiVersionCache = newHermeticProvidersClient(t, tr)

	res, err := c.GetResource(context.Background(), resourceID, "Microsoft.HermeticMissing/widgets")
	if err != nil {
		t.Fatalf("GetResource should succeed with fallback API version: %v", err)
	}
	if res.Name != "w-1" || res.ResourceGroup != "myRG" {
		t.Errorf("unexpected resource: %+v", res)
	}
}

// --- Shared error paths for all list operations ---

func TestListOperationsHermeticErrors(t *testing.T) {
	ops := []struct {
		name string
		run  func(ctx context.Context, tr policy.Transporter) error
	}{
		{"ListSubscriptions", func(ctx context.Context, tr policy.Transporter) error {
			_, err := newHermeticSubscriptionsClient(t, tr).ListSubscriptions(ctx)
			return err
		}},
		{"ListResourceGroups", func(ctx context.Context, tr policy.Transporter) error {
			_, err := newHermeticResourceGroupsClient(t, tr).ListResourceGroups(ctx)
			return err
		}},
		{"ListResourcesByResourceGroup", func(ctx context.Context, tr policy.Transporter) error {
			_, err := newHermeticResourcesClient(t, tr).ListResourcesByResourceGroup(ctx, "myRG")
			return err
		}},
	}

	for _, op := range ops {
		t.Run(op.name+"/http error", func(t *testing.T) {
			tr := staticTransport(http.StatusForbidden, `{"error":{"code":"AuthorizationFailed","message":"no access"}}`)
			err := op.run(context.Background(), tr)
			if err == nil {
				t.Fatal("expected error for 403 response")
			}
			var respErr *azcore.ResponseError
			if !errors.As(err, &respErr) || respErr.StatusCode != http.StatusForbidden {
				t.Errorf("expected azcore.ResponseError with status 403, got: %v", err)
			}
			if got := tr.calls.Load(); got != 1 {
				t.Errorf("made %d HTTP calls, want 1 (retries disabled)", got)
			}
		})

		t.Run(op.name+"/malformed json", func(t *testing.T) {
			tr := staticTransport(http.StatusOK, `{"value": [ this is not json`)
			if err := op.run(context.Background(), tr); err == nil {
				t.Fatal("expected error for malformed JSON body")
			}
		})

		t.Run(op.name+"/context cancelled", func(t *testing.T) {
			tr := &fakeTransport{handler: func(req *http.Request) (*http.Response, error) {
				t.Error("HTTP call made despite cancelled context")
				return jsonResponse(req, http.StatusOK, `{"value":[]}`), nil
			}}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if err := op.run(ctx, tr); err == nil {
				t.Fatal("expected error for cancelled context")
			}
			if got := tr.calls.Load(); got != 0 {
				t.Errorf("made %d HTTP calls with cancelled context, want 0", got)
			}
		})
	}
}

// --- API version cache ---

func TestGetLatestAPIVersionHermeticCuratedHit(t *testing.T) {
	tr := &fakeTransport{handler: func(req *http.Request) (*http.Response, error) {
		t.Error("curated cache hit must not make HTTP calls")
		return jsonResponse(req, http.StatusOK, `{}`), nil
	}}
	c := newHermeticProvidersClient(t, tr)

	for _, resourceType := range []string{"Microsoft.Storage/storageAccounts", "MICROSOFT.STORAGE/STORAGEACCOUNTS"} {
		version, err := c.GetLatestAPIVersion(context.Background(), resourceType)
		if err != nil {
			t.Fatalf("GetLatestAPIVersion(%s): %v", resourceType, err)
		}
		if version == "" {
			t.Errorf("GetLatestAPIVersion(%s) returned empty version", resourceType)
		}
	}
	if got := tr.calls.Load(); got != 0 {
		t.Errorf("made %d HTTP calls, want 0", got)
	}
}

func TestGetLatestAPIVersionHermeticFetchAndCache(t *testing.T) {
	// Unique type so the shared global cache is not polluted by other tests.
	const resourceType = "Microsoft.HermeticFetch/widgets"
	key := strings.ToLower(resourceType)
	t.Cleanup(func() {
		globalAPICacheMux.Lock()
		delete(globalAPICache, key)
		globalAPICacheMux.Unlock()
	})

	body := `{"namespace":"Microsoft.HermeticFetch","resourceTypes":[
		{"resourceType":"gadgets","apiVersions":["2023-05-01"]},
		{"resourceType":"widgets","apiVersions":["2025-01-01","2024-01-01"]}
	]}`
	tr := staticTransport(http.StatusOK, body)
	c := newHermeticProvidersClient(t, tr)

	version, err := c.GetLatestAPIVersion(context.Background(), resourceType)
	if err != nil {
		t.Fatalf("GetLatestAPIVersion: %v", err)
	}
	if version != "2025-01-01" {
		t.Errorf("version = %q, want 2025-01-01 (first/latest)", version)
	}
	if got := tr.calls.Load(); got != 1 {
		t.Fatalf("made %d HTTP calls, want 1", got)
	}

	// Second lookup (different case) must be served from the runtime cache.
	version, err = c.GetLatestAPIVersion(context.Background(), strings.ToUpper(resourceType))
	if err != nil {
		t.Fatalf("second GetLatestAPIVersion: %v", err)
	}
	if version != "2025-01-01" {
		t.Errorf("cached version = %q, want 2025-01-01", version)
	}
	if got := tr.calls.Load(); got != 1 {
		t.Errorf("made %d HTTP calls after cache hit, want 1", got)
	}
}

func TestGetLatestAPIVersionHermeticErrors(t *testing.T) {
	t.Run("invalid format", func(t *testing.T) {
		c := &APIVersionCache{} // nil client: format check must fail before any I/O
		if _, err := c.GetLatestAPIVersion(context.Background(), "not-a-resource-type"); err == nil {
			t.Fatal("expected error for invalid resource type format")
		}
	})

	t.Run("type not found", func(t *testing.T) {
		tr := staticTransport(http.StatusOK, `{"namespace":"Microsoft.HermeticNotFound","resourceTypes":[{"resourceType":"other","apiVersions":["2024-01-01"]}]}`)
		c := newHermeticProvidersClient(t, tr)
		if _, err := c.GetLatestAPIVersion(context.Background(), "Microsoft.HermeticNotFound/widgets"); err == nil {
			t.Fatal("expected error when resource type is absent from provider response")
		}
	})

	t.Run("empty api versions", func(t *testing.T) {
		tr := staticTransport(http.StatusOK, `{"namespace":"Microsoft.HermeticEmpty","resourceTypes":[{"resourceType":"widgets","apiVersions":[]}]}`)
		c := newHermeticProvidersClient(t, tr)
		if _, err := c.GetLatestAPIVersion(context.Background(), "Microsoft.HermeticEmpty/widgets"); err == nil {
			t.Fatal("expected error when resource type has no API versions")
		}
	})

	t.Run("http error", func(t *testing.T) {
		tr := staticTransport(http.StatusForbidden, `{"error":{"code":"AuthorizationFailed","message":"no access"}}`)
		c := newHermeticProvidersClient(t, tr)
		_, err := c.GetLatestAPIVersion(context.Background(), "Microsoft.HermeticDenied/widgets")
		if err == nil {
			t.Fatal("expected error for 403 provider response")
		}
		var respErr *azcore.ResponseError
		if !errors.As(err, &respErr) || respErr.StatusCode != http.StatusForbidden {
			t.Errorf("expected azcore.ResponseError with status 403, got: %v", err)
		}
	})
}

// --- GetUserInfo (JWT claim handling via the real method) ---

func makeTestJWT(t *testing.T, claims jwt.MapClaims) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodNone, claims)
	s, err := token.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("sign test JWT: %v", err)
	}
	return s
}

func TestGetUserInfoHermetic(t *testing.T) {
	t.Run("user with upn and name", func(t *testing.T) {
		token := makeTestJWT(t, jwt.MapClaims{
			"tid": "tenant-1", "oid": "object-1",
			"upn": "user@example.com", "name": "Test User",
		})
		c := &Client{credential: &fakeCredential{token: token}}
		user, err := c.GetUserInfo(context.Background())
		if err != nil {
			t.Fatalf("GetUserInfo: %v", err)
		}
		if user.Type != "user" || user.UserPrincipalName != "user@example.com" ||
			user.DisplayName != "Test User" || user.TenantID != "tenant-1" {
			t.Errorf("unexpected user: %+v", user)
		}
	})

	t.Run("user preferred_username fallback", func(t *testing.T) {
		token := makeTestJWT(t, jwt.MapClaims{
			"tid": "tenant-1", "preferred_username": "preferred@example.com",
		})
		c := &Client{credential: &fakeCredential{token: token}}
		user, err := c.GetUserInfo(context.Background())
		if err != nil {
			t.Fatalf("GetUserInfo: %v", err)
		}
		if user.Type != "user" || user.UserPrincipalName != "preferred@example.com" {
			t.Errorf("unexpected user: %+v", user)
		}
		// No name claim: display name falls back to UPN
		if user.DisplayName != user.UserPrincipalName {
			t.Errorf("DisplayName = %q, want fallback to UPN", user.DisplayName)
		}
	})

	t.Run("service principal app-only", func(t *testing.T) {
		token := makeTestJWT(t, jwt.MapClaims{
			"tid": "tenant-1", "oid": "sp-object", "appid": "app-123",
		})
		c := &Client{credential: &fakeCredential{token: token}}
		user, err := c.GetUserInfo(context.Background())
		if err != nil {
			t.Fatalf("GetUserInfo: %v", err)
		}
		if user.Type != "serviceprincipal" || user.UserPrincipalName != "app-123" || user.DisplayName != "app-123" {
			t.Errorf("unexpected user: %+v", user)
		}
	})

	t.Run("invalid token", func(t *testing.T) {
		c := &Client{credential: &fakeCredential{token: "not-a-jwt"}}
		if _, err := c.GetUserInfo(context.Background()); err == nil {
			t.Fatal("expected error for invalid token")
		}
	})

	t.Run("credential error", func(t *testing.T) {
		c := &Client{credential: &fakeCredential{err: errors.New("auth unavailable")}}
		if _, err := c.GetUserInfo(context.Background()); err == nil {
			t.Fatal("expected error when credential fails")
		}
	})
}

func TestVerifyAuthenticationHermetic(t *testing.T) {
	c := &Client{credential: &fakeCredential{token: "fake-token"}}
	if err := c.VerifyAuthentication(context.Background()); err != nil {
		t.Fatalf("VerifyAuthentication with fake credential: %v", err)
	}

	c = &Client{credential: &fakeCredential{err: errors.New("auth unavailable")}}
	if err := c.VerifyAuthentication(context.Background()); err == nil {
		t.Fatal("expected error when credential fails")
	}
}
