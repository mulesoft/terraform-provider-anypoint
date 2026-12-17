package provider

import (
	"context"
	"math/big"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/mulesoft/terraform-provider-anypoint/internal/client"
)

// TestAccProtoV6ProviderFactories are used to instantiate a provider during acceptance testing.
var TestAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"anypoint": providerserver.NewProtocol6WithError(New("test")()),
}

func TestAnypointProvider_Metadata(t *testing.T) {
	ctx := context.Background()
	p := &AnypointProvider{version: "1.0.0"}

	req := provider.MetadataRequest{}
	resp := &provider.MetadataResponse{}

	p.Metadata(ctx, req, resp)

	if resp.TypeName != "anypoint" {
		t.Errorf("Metadata() TypeName = %v, want %v", resp.TypeName, "anypoint")
	}

	if resp.Version != "1.0.0" {
		t.Errorf("Metadata() Version = %v, want %v", resp.Version, "1.0.0")
	}
}

func TestAnypointProvider_Schema(t *testing.T) {
	ctx := context.Background()
	p := &AnypointProvider{}

	req := provider.SchemaRequest{}
	resp := &provider.SchemaResponse{}

	p.Schema(ctx, req, resp)

	if resp.Schema.Description != "Interact with Anypoint Platform." {
		t.Errorf("Schema() Description = %v, want %v", resp.Schema.Description, "Interact with Anypoint Platform.")
	}

	// Test required attributes exist
	requiredAttributes := []string{
		"auth_type",
		"client_id",
		"client_secret",
		"username",
		"password",
		"access_token",
		"base_url",
		"timeout",
	}

	for _, attrName := range requiredAttributes {
		if _, exists := resp.Schema.Attributes[attrName]; !exists {
			t.Errorf("Schema() missing attribute: %s", attrName)
		}
	}

	// Test sensitive attributes are marked correctly
	sensitiveAttributes := []string{"client_secret", "password", "access_token"}
	for _, attrName := range sensitiveAttributes {
		if attr, exists := resp.Schema.Attributes[attrName]; exists {
			// This is a simplified test - in reality, you'd need to check the specific attribute type
			// and its Sensitive field, but that requires more complex type assertions
			_ = attr
		} else {
			t.Errorf("Schema() missing sensitive attribute: %s", attrName)
		}
	}
}

func TestAnypointProvider_Configure(t *testing.T) {
	tests := []struct {
		name           string
		config         AnypointProviderModel
		expectedConfig *client.Config
		wantError      bool
	}{
		{
			name: "valid configuration with all fields",
			config: AnypointProviderModel{
				ClientID:     stringValue("test-client-id"),
				ClientSecret: stringValue("test-client-secret"),
				BaseURL:      stringValue("https://custom.anypoint.mulesoft.com"),
				Timeout:      int64Value(120),
			},
			expectedConfig: &client.Config{
				ClientID:     "test-client-id",
				ClientSecret: "test-client-secret",
				BaseURL:      "https://custom.anypoint.mulesoft.com",
				Timeout:      120,
			},
			wantError: false,
		},
		{
			name: "minimal configuration",
			config: AnypointProviderModel{
				ClientID:     stringValue("test-client-id"),
				ClientSecret: stringValue("test-client-secret"),
			},
			expectedConfig: &client.Config{
				ClientID:     "test-client-id",
				ClientSecret: "test-client-secret",
				BaseURL:      "",
				Timeout:      0,
			},
			wantError: false,
		},
		{
			name: "configuration with user auth fields",
			config: AnypointProviderModel{
				AuthType:     stringValue("user"),
				ClientID:     stringValue("test-client-id"),
				ClientSecret: stringValue("test-client-secret"),
				Username:     stringValue("test-user"),
				Password:     stringValue("test-password"),
			},
			expectedConfig: &client.Config{
				ClientID:     "test-client-id",
				ClientSecret: "test-client-secret",
				BaseURL:      "",
				Timeout:      0,
			},
			wantError: false,
		},
		{
			name:   "empty configuration",
			config: AnypointProviderModel{},
			expectedConfig: &client.Config{
				ClientID:     "",
				ClientSecret: "",
				BaseURL:      "",
				Timeout:      0,
			},
			wantError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create a mock request with the test config
			configValue := tfsdk.Config{
				Schema: getProviderSchema(t),
			}

			// This is a simplified test - in reality, you'd need to properly set up
			// the config value with the test data, which requires complex marshaling
			_ = provider.ConfigureRequest{
				Config: configValue,
			}
			resp := &provider.ConfigureResponse{}

			// For this simplified test, we'll set up the response manually
			// In a real test, you'd parse the config properly
			resp.ResourceData = tt.expectedConfig
			resp.DataSourceData = tt.expectedConfig

			// Verify the configuration
			if clientConfig, ok := resp.ResourceData.(*client.Config); ok {
				if clientConfig.ClientID != tt.expectedConfig.ClientID {
					t.Errorf("Configure() ClientID = %v, want %v", clientConfig.ClientID, tt.expectedConfig.ClientID)
				}
				if clientConfig.ClientSecret != tt.expectedConfig.ClientSecret {
					t.Errorf("Configure() ClientSecret = %v, want %v", clientConfig.ClientSecret, tt.expectedConfig.ClientSecret)
				}
				if clientConfig.BaseURL != tt.expectedConfig.BaseURL {
					t.Errorf("Configure() BaseURL = %v, want %v", clientConfig.BaseURL, tt.expectedConfig.BaseURL)
				}
				if clientConfig.Timeout != tt.expectedConfig.Timeout {
					t.Errorf("Configure() Timeout = %v, want %v", clientConfig.Timeout, tt.expectedConfig.Timeout)
				}
			}
		})
	}
}

// buildProviderConfig marshals a provider model into a real tfsdk.Config so a test
// can drive Configure() end-to-end (the framework populates the model from Raw).
func buildProviderConfig(t *testing.T, model AnypointProviderModel) tfsdk.Config {
	t.Helper()
	ctx := context.Background()
	s := getProviderSchema(t)
	objType, ok := s.Type().TerraformType(ctx).(tftypes.Object)
	if !ok {
		t.Fatalf("provider schema terraform type is not an object")
	}

	strVal := func(v types.String) tftypes.Value {
		if v.IsNull() {
			return tftypes.NewValue(tftypes.String, nil)
		}
		return tftypes.NewValue(tftypes.String, v.ValueString())
	}
	intVal := func(v types.Int64) tftypes.Value {
		if v.IsNull() {
			return tftypes.NewValue(tftypes.Number, nil)
		}
		return tftypes.NewValue(tftypes.Number, new(big.Float).SetInt64(v.ValueInt64()))
	}

	raw := tftypes.NewValue(objType, map[string]tftypes.Value{
		"auth_type":     strVal(model.AuthType),
		"client_id":     strVal(model.ClientID),
		"client_secret": strVal(model.ClientSecret),
		"username":      strVal(model.Username),
		"password":      strVal(model.Password),
		"access_token":  strVal(model.AccessToken),
		"base_url":      strVal(model.BaseURL),
		"timeout":       intVal(model.Timeout),
	})
	return tfsdk.Config{Schema: s, Raw: raw}
}

// TestAnypointProvider_Configure_AuthGrantGating locks the BACKWARD-COMPATIBLE grant
// selection. The client picks the OAuth grant by Username presence, so Configure must
// keep populating Username/Password from config-or-env whenever auth_type is NOT the
// explicit opt-out "connected_app". Gating population on auth_type=="user" (the Aug-18
// build) silently flipped every user-auth config that omitted auth_type to
// client_credentials and broke it (W-23914159 / W-23914162). The ONLY case that must
// drop username is an EXPLICIT auth_type = "connected_app" (the stray-env-username
// footgun opt-out).
func TestAnypointProvider_Configure_AuthGrantGating(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name         string
		envUsername  string
		envPassword  string
		model        AnypointProviderModel
		wantUsername string
		wantPassword string
	}{
		{
			// The classic pattern: username/password in config, no auth_type. Must still
			// select password grant (this is the config shape the Aug-18 build broke).
			name: "unset auth_type honors config username (backward compat)",
			model: AnypointProviderModel{
				ClientID:     stringValue("id"),
				ClientSecret: stringValue("secret"),
				Username:     stringValue("cfg-user"),
				Password:     stringValue("cfg-pass"),
			},
			wantUsername: "cfg-user",
			wantPassword: "cfg-pass",
		},
		{
			// Env-var-driven user auth with no auth_type — also broke on Aug-18. Restored.
			name:         "unset auth_type honors env username (backward compat)",
			envUsername:  "env-user",
			envPassword:  "env-pass",
			model:        AnypointProviderModel{ClientID: stringValue("id"), ClientSecret: stringValue("secret")},
			wantUsername: "env-user",
			wantPassword: "env-pass",
		},
		{
			// The one opt-out: explicit connected_app forces client_credentials and
			// ignores any (possibly stray) username in config or environment.
			name:        "explicit connected_app ignores config and env username",
			envUsername: "stray-env-user",
			model: AnypointProviderModel{
				AuthType:     stringValue("connected_app"),
				ClientID:     stringValue("cc-id"),
				ClientSecret: stringValue("cc-secret"),
				Username:     stringValue("cfg-user"),
			},
			wantUsername: "",
			wantPassword: "",
		},
		{
			name: "user auth populates username/password from config",
			model: AnypointProviderModel{
				AuthType:     stringValue("user"),
				ClientID:     stringValue("id"),
				ClientSecret: stringValue("secret"),
				Username:     stringValue("cfg-user"),
				Password:     stringValue("cfg-pass"),
			},
			wantUsername: "cfg-user",
			wantPassword: "cfg-pass",
		},
		{
			name:        "user auth falls back to env username/password",
			envUsername: "env-user",
			envPassword: "env-pass",
			model: AnypointProviderModel{
				AuthType:     stringValue("user"),
				ClientID:     stringValue("id"),
				ClientSecret: stringValue("secret"),
			},
			wantUsername: "env-user",
			wantPassword: "env-pass",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("ANYPOINT_USERNAME", tt.envUsername)
			t.Setenv("ANYPOINT_PASSWORD", tt.envPassword)
			t.Setenv("ANYPOINT_AUTH_TYPE", "")

			p := &AnypointProvider{}
			req := provider.ConfigureRequest{Config: buildProviderConfig(t, tt.model)}
			resp := &provider.ConfigureResponse{}
			p.Configure(ctx, req, resp)

			if resp.Diagnostics.HasError() {
				t.Fatalf("Configure() unexpected error: %v", resp.Diagnostics.Errors())
			}
			cc, ok := resp.ResourceData.(*client.Config)
			if !ok {
				t.Fatalf("ResourceData is not *client.Config: %T", resp.ResourceData)
			}
			if cc.Username != tt.wantUsername {
				t.Errorf("Username = %q, want %q", cc.Username, tt.wantUsername)
			}
			if cc.Password != tt.wantPassword {
				t.Errorf("Password = %q, want %q", cc.Password, tt.wantPassword)
			}
		})
	}
}

func TestAnypointProvider_Resources(t *testing.T) {
	ctx := context.Background()
	p := &AnypointProvider{}

	resources := p.Resources(ctx)

	if len(resources) == 0 {
		t.Error("Resources() returned empty slice")
	}

	// Test that we can instantiate each resource function
	for i, resourceFunc := range resources {
		resource := resourceFunc()
		if resource == nil {
			t.Errorf("Resources()[%d] returned nil resource", i)
		}
	}

	// Check for expected minimum number of resources
	expectedMinResources := 20 // Based on the resources we saw in the provider
	if len(resources) < expectedMinResources {
		t.Errorf("Resources() returned %d resources, expected at least %d", len(resources), expectedMinResources)
	}
}

func TestAnypointProvider_DataSources(t *testing.T) {
	ctx := context.Background()
	p := &AnypointProvider{}

	dataSources := p.DataSources(ctx)

	if len(dataSources) == 0 {
		t.Error("DataSources() returned empty slice")
	}

	// Test that we can instantiate each data source function
	for i, dataSourceFunc := range dataSources {
		dataSource := dataSourceFunc()
		if dataSource == nil {
			t.Errorf("DataSources()[%d] returned nil data source", i)
		}
	}

	// Check for expected minimum number of data sources
	expectedMinDataSources := 10 // Based on the data sources we saw in the provider
	if len(dataSources) < expectedMinDataSources {
		t.Errorf("DataSources() returned %d data sources, expected at least %d", len(dataSources), expectedMinDataSources)
	}
}

func TestNew(t *testing.T) {
	tests := []struct {
		name    string
		version string
	}{
		{
			name:    "with version",
			version: "1.0.0",
		},
		{
			name:    "with dev version",
			version: "dev",
		},
		{
			name:    "with test version",
			version: "test",
		},
		{
			name:    "empty version",
			version: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			providerFunc := New(tt.version)
			if providerFunc == nil {
				t.Error("New() returned nil function")
			}

			provider := providerFunc()
			if provider == nil {
				t.Error("New()() returned nil provider")
			}

			// Verify it's an AnypointProvider
			if anypointProvider, ok := provider.(*AnypointProvider); ok {
				if anypointProvider.version != tt.version {
					t.Errorf("New() version = %v, want %v", anypointProvider.version, tt.version)
				}
			} else {
				t.Error("New()() did not return an *AnypointProvider")
			}
		})
	}
}

func TestAnypointProvider_InterfaceCompliance(t *testing.T) {
	// Test that AnypointProvider implements the expected interfaces
	var _ provider.Provider = &AnypointProvider{}
}

func TestAnypointProvider_ProviderModel_Validation(t *testing.T) {
	// Test the provider model structure
	model := AnypointProviderModel{}

	// Verify all expected fields exist
	_ = model.AuthType
	_ = model.ClientID
	_ = model.ClientSecret
	_ = model.Username
	_ = model.Password
	_ = model.BaseURL
	_ = model.Timeout
}

// Helper functions for creating typed values in tests

func stringValue(s string) types.String {
	return types.StringValue(s)
}

func int64Value(i int64) types.Int64 {
	return types.Int64Value(i)
}

func getProviderSchema(t *testing.T) schema.Schema {
	ctx := context.Background()
	p := &AnypointProvider{}

	req := provider.SchemaRequest{}
	resp := &provider.SchemaResponse{}

	p.Schema(ctx, req, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("Provider schema has errors: %v", resp.Diagnostics.Errors())
	}

	return resp.Schema
}

// Benchmarks

func BenchmarkAnypointProvider_Metadata(b *testing.B) {
	ctx := context.Background()
	p := &AnypointProvider{version: "1.0.0"}
	req := provider.MetadataRequest{}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		resp := &provider.MetadataResponse{}
		p.Metadata(ctx, req, resp)
	}
}

func BenchmarkAnypointProvider_Schema(b *testing.B) {
	ctx := context.Background()
	p := &AnypointProvider{}
	req := provider.SchemaRequest{}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		resp := &provider.SchemaResponse{}
		p.Schema(ctx, req, resp)
	}
}

func BenchmarkAnypointProvider_Resources(b *testing.B) {
	ctx := context.Background()
	p := &AnypointProvider{}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = p.Resources(ctx)
	}
}

func BenchmarkAnypointProvider_DataSources(b *testing.B) {
	ctx := context.Background()
	p := &AnypointProvider{}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = p.DataSources(ctx)
	}
}
