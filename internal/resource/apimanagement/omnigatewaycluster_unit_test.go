package apimanagement

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/mulesoft/terraform-provider-anypoint/internal/testutil"
)

func TestNewOmniGatewayClusterResource(t *testing.T) {
	r := NewOmniGatewayClusterResource()
	if _, ok := r.(resource.ResourceWithConfigure); !ok {
		t.Fatal("resource should implement ResourceWithConfigure")
	}
	if _, ok := r.(resource.ResourceWithImportState); !ok {
		t.Fatal("resource should implement ResourceWithImportState")
	}
	if _, ok := r.(resource.ResourceWithValidateConfig); !ok {
		t.Fatal("resource should implement ResourceWithValidateConfig")
	}
}

func TestOmniGatewayClusterResource_MetadataAndSchema(t *testing.T) {
	r := NewOmniGatewayClusterResource()
	testutil.TestResourceMetadata(t, r, "_managed_omni_gateway_cluster")
	testutil.TestResourceSchema(t, r,
		[]string{"name", "environment_id", "target_id", "runtime_version", "ingress", "egress", "runtime_configuration", "sharing"},
		[]string{"description", "organization_id", "release_channel", "scaling"},
		[]string{"id", "target_name", "target_type", "region", "status", "created_at", "updated_at"},
	)
}

func TestOmniGatewayClusterResource_UpdateRequestOmitsIdentity(t *testing.T) {
	ids, diags := types.ListValueFrom(context.Background(), types.StringType, []string{"env-1"})
	if diags.HasError() {
		t.Fatal(diags)
	}
	model := OmniGatewayClusterResourceModel{
		Name:                 types.StringValue("orders-cluster"),
		Description:          types.StringValue("orders"),
		TargetID:             types.StringValue("rtf-1"),
		ReleaseChannel:       types.StringValue("lts"),
		RuntimeVersion:       types.StringValue("1.15.0"),
		Ingress:              &ClusterIngressModel{LastMileSecurity: types.BoolValue(true), ForwardSSLSession: types.BoolValue(false)},
		Egress:               &ClusterEgressModel{Enabled: types.BoolValue(true)},
		RuntimeConfiguration: types.StringValue(`{"connectionBufferLimits":{"global":1048576}}`),
		Sharing: &ClusterSharingModel{Rules: []ClusterSharingRuleModel{{
			Organizations: ClusterOrganizationModel{Kind: types.StringValue("id"), ID: types.StringValue("bg-1")},
			Environments:  ClusterEnvironmentModel{Kind: types.StringValue("ids"), IDs: ids},
		}}},
		Scaling: &ClusterScalingModel{MaxShardReplicas: types.Int64Value(3), MaxBGShards: types.Int64Value(2)},
	}
	body, err := model.updateRequest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got["name"]; ok {
		t.Errorf("update included name")
	}
	if _, ok := got["targetId"]; ok {
		t.Errorf("update included targetId")
	}
	if got["scaling"].(map[string]any)["maxShardReplicas"].(float64) != 3 {
		t.Errorf("scaling = %v", got["scaling"])
	}
	rule := got["sharing"].(map[string]any)["rules"].([]any)[0].(map[string]any)
	if rule["organizations"].(map[string]any)["id"] != "bg-1" {
		t.Errorf("organization selector = %v", rule["organizations"])
	}
}

func TestOmniGatewayClusterResource_RuntimeConfigurationPreservesFormatting(t *testing.T) {
	configured := `{ "timeouts" : { "upstreamResponseSeconds" : 15 } }`
	if !jsonSemanticallyEqual(configured, json.RawMessage(`{"timeouts":{"upstreamResponseSeconds":15}}`)) {
		t.Fatal("equivalent JSON was treated as a change")
	}
	if jsonSemanticallyEqual(configured, json.RawMessage(`{"timeouts":{"upstreamResponseSeconds":16}}`)) {
		t.Fatal("different JSON was treated as equal")
	}
	if err := validateRuntimeConfiguration(`["not","an","object"]`); err == nil {
		t.Fatal("an array was accepted")
	}
}

func TestOmniGatewayClusterResource_ImportState(t *testing.T) {
	ctx := context.Background()
	r := NewOmniGatewayClusterResource().(*OmniGatewayClusterResource)
	schemaResp := &resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, schemaResp)
	stateType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	values := map[string]tftypes.Value{}
	for name, attrType := range stateType.AttributeTypes {
		values[name] = tftypes.NewValue(attrType, nil)
	}
	rawState := tftypes.NewValue(stateType, values)

	t.Run("three part", func(t *testing.T) {
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: rawState}}
		r.ImportState(ctx, resource.ImportStateRequest{ID: "org-1/env-2/cluster-3"}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
		var got OmniGatewayClusterResourceModel
		if diags := resp.State.Get(ctx, &got); diags.HasError() {
			t.Fatal(diags)
		}
		if got.OrganizationID.ValueString() != "org-1" || got.EnvironmentID.ValueString() != "env-2" || got.ID.ValueString() != "cluster-3" {
			t.Fatalf("imported = %s %s %s", got.OrganizationID, got.EnvironmentID, got.ID)
		}
	})

	t.Run("two part", func(t *testing.T) {
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: rawState}}
		r.ImportState(ctx, resource.ImportStateRequest{ID: "env-2/cluster-3"}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
		var got OmniGatewayClusterResourceModel
		if diags := resp.State.Get(ctx, &got); diags.HasError() {
			t.Fatal(diags)
		}
		if !got.OrganizationID.IsNull() || got.EnvironmentID.ValueString() != "env-2" || got.ID.ValueString() != "cluster-3" {
			t.Fatalf("imported = null:%v %s %s", got.OrganizationID.IsNull(), got.EnvironmentID, got.ID)
		}
	})

	t.Run("invalid", func(t *testing.T) {
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: rawState}}
		r.ImportState(ctx, resource.ImportStateRequest{ID: "only-one"}, resp)
		if !resp.Diagnostics.HasError() {
			t.Fatal("expected an error")
		}
	})
}
