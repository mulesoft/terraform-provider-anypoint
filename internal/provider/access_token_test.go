package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/provider"

	"github.com/mulesoft/terraform-provider-anypoint/internal/client"
)

func TestAnypointProvider_Configure_AccessToken(t *testing.T) {
	ctx := context.Background()
	p := &AnypointProvider{}
	req := provider.ConfigureRequest{Config: buildProviderConfig(t, AnypointProviderModel{
		AccessToken: stringValue("bearer-from-sso"),
	})}
	resp := &provider.ConfigureResponse{}
	p.Configure(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Configure: %v", resp.Diagnostics.Errors())
	}
	cc, ok := resp.ResourceData.(*client.Config)
	if !ok {
		t.Fatalf("ResourceData type %T", resp.ResourceData)
	}
	if cc.Token != "bearer-from-sso" {
		t.Errorf("Token = %q", cc.Token)
	}
	if cc.ClientID != "" || cc.ClientSecret != "" {
		t.Errorf("login fields were set: id=%q secret=%q", cc.ClientID, cc.ClientSecret)
	}
	ds, ok := resp.DataSourceData.(*client.Config)
	if !ok || ds.Token != "bearer-from-sso" {
		t.Fatalf("data source config token = %v", resp.DataSourceData)
	}
}

func TestAnypointProvider_Configure_AccessTokenFromEnv(t *testing.T) {
	t.Setenv("ANYPOINT_ACCESS_TOKEN", "bearer-from-env")
	t.Setenv("ANYPOINT_CLIENT_ID", "")
	ctx := context.Background()
	p := &AnypointProvider{}
	req := provider.ConfigureRequest{Config: buildProviderConfig(t, AnypointProviderModel{})}
	resp := &provider.ConfigureResponse{}
	p.Configure(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Configure: %v", resp.Diagnostics.Errors())
	}
	cc := resp.ResourceData.(*client.Config)
	if cc.Token != "bearer-from-env" {
		t.Errorf("Token = %q", cc.Token)
	}
}

func TestAnypointProvider_ValidateConfig_AccessTokenSkipsLoginFields(t *testing.T) {
	ctx := context.Background()
	p := &AnypointProvider{}
	req := provider.ValidateConfigRequest{Config: buildProviderConfig(t, AnypointProviderModel{
		AccessToken: stringValue("bearer-from-sso"),
	})}
	resp := &provider.ValidateConfigResponse{}
	p.ValidateConfig(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("ValidateConfig with only access_token: %v", resp.Diagnostics.Errors())
	}
}

func TestAnypointProvider_Configure_EnvTokenDoesNotReplaceClientID(t *testing.T) {
	t.Setenv("ANYPOINT_ACCESS_TOKEN", "stray-env-token")
	ctx := context.Background()
	p := &AnypointProvider{}
	req := provider.ConfigureRequest{Config: buildProviderConfig(t, AnypointProviderModel{
		ClientID:     stringValue("cfg-id"),
		ClientSecret: stringValue("cfg-secret"),
	})}
	resp := &provider.ConfigureResponse{}
	p.Configure(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Configure: %v", resp.Diagnostics.Errors())
	}
	cc := resp.ResourceData.(*client.Config)
	if cc.Token != "" {
		t.Errorf("Token = %q, stray env token replaced client id", cc.Token)
	}
	if cc.ClientID != "cfg-id" || cc.ClientSecret != "cfg-secret" {
		t.Errorf("client id/secret = %q / %q", cc.ClientID, cc.ClientSecret)
	}
}

func TestAnypointProvider_Configure_ExplicitTokenWinsOverClientID(t *testing.T) {
	ctx := context.Background()
	p := &AnypointProvider{}
	req := provider.ConfigureRequest{Config: buildProviderConfig(t, AnypointProviderModel{
		AuthType:     stringValue("user"),
		ClientID:     stringValue("cfg-id"),
		ClientSecret: stringValue("cfg-secret"),
		Username:     stringValue("user"),
		Password:     stringValue("pass"),
		AccessToken:  stringValue("explicit-token"),
	})}
	resp := &provider.ConfigureResponse{}
	p.Configure(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Configure: %v", resp.Diagnostics.Errors())
	}
	cc := resp.ResourceData.(*client.Config)
	if cc.Token != "explicit-token" {
		t.Errorf("Token = %q, want explicit-token", cc.Token)
	}
}

func TestAnypointProvider_ValidateConfig_StillRequiresClientID(t *testing.T) {
	ctx := context.Background()
	p := &AnypointProvider{}
	req := provider.ValidateConfigRequest{Config: buildProviderConfig(t, AnypointProviderModel{})}
	resp := &provider.ValidateConfigResponse{}
	p.ValidateConfig(ctx, req, resp)
	if !resp.Diagnostics.HasError() {
		t.Fatal("ValidateConfig with no credentials should fail")
	}
	found := false
	for _, d := range resp.Diagnostics.Errors() {
		if strings.Contains(d.Summary(), "Client ID") || strings.Contains(d.Detail(), "client_id") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a client_id error, got %v", resp.Diagnostics.Errors())
	}
}
