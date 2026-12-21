package apimanagement

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mulesoft/terraform-provider-anypoint/internal/client"
	apimgmt "github.com/mulesoft/terraform-provider-anypoint/internal/client/apimanagement"
)

var (
	_ datasource.DataSource              = &OmniGatewayClusterSingleDataSource{}
	_ datasource.DataSourceWithConfigure = &OmniGatewayClusterSingleDataSource{}
)

// OmniGatewayClusterSingleDataSource reads one Dynamic Omni Gateway cluster.
type OmniGatewayClusterSingleDataSource struct {
	client *apimgmt.OmniGatewayClusterClient
}

type OmniGatewayClusterSingleModel struct {
	ID                   types.String `tfsdk:"id"`
	Name                 types.String `tfsdk:"name"`
	Description          types.String `tfsdk:"description"`
	OrganizationID       types.String `tfsdk:"organization_id"`
	EnvironmentID        types.String `tfsdk:"environment_id"`
	TargetID             types.String `tfsdk:"target_id"`
	TargetName           types.String `tfsdk:"target_name"`
	TargetType           types.String `tfsdk:"target_type"`
	Region               types.String `tfsdk:"region"`
	ReleaseChannel       types.String `tfsdk:"release_channel"`
	RuntimeVersion       types.String `tfsdk:"runtime_version"`
	RuntimeConfiguration types.String `tfsdk:"runtime_configuration"`
	Status               types.String `tfsdk:"status"`
	CreatedAt            types.String `tfsdk:"created_at"`
	UpdatedAt            types.String `tfsdk:"updated_at"`
	LastMileSecurity     types.Bool   `tfsdk:"last_mile_security"`
	ForwardSSLSession    types.Bool   `tfsdk:"forward_ssl_session"`
	EgressEnabled        types.Bool   `tfsdk:"egress_enabled"`
	MaxShardReplicas     types.Int64  `tfsdk:"max_shard_replicas"`
	MaxBGShards          types.Int64  `tfsdk:"max_bg_shards"`
}

// NewOmniGatewayClusterSingleDataSource returns the single-cluster data source.
func NewOmniGatewayClusterSingleDataSource() datasource.DataSource {
	return &OmniGatewayClusterSingleDataSource{}
}

func (d *OmniGatewayClusterSingleDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_managed_omni_gateway_cluster"
}

func (d *OmniGatewayClusterSingleDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads one Dynamic Omni Gateway cluster by ID.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Cluster UUID.",
				Required:    true,
			},
			"environment_id": schema.StringAttribute{
				Description: "Environment that owns the cluster, or an environment the cluster is shared with.",
				Required:    true,
			},
			"organization_id": schema.StringAttribute{
				Description: "Organization to read from. Defaults to the provider organization.",
				Optional:    true,
				Computed:    true,
			},
			"name":                  schema.StringAttribute{Description: "Cluster name.", Computed: true},
			"description":           schema.StringAttribute{Description: "Cluster description.", Computed: true},
			"target_id":             schema.StringAttribute{Description: "Private space UUID, Runtime Fabric id, or shared-space slug.", Computed: true},
			"target_name":           schema.StringAttribute{Description: "Display name of the deployment target.", Computed: true},
			"target_type":           schema.StringAttribute{Description: "private-space, shared-space, or runtime-fabric.", Computed: true},
			"region":                schema.StringAttribute{Description: "Region reported for the target.", Computed: true},
			"release_channel":       schema.StringAttribute{Description: "Release channel.", Computed: true},
			"runtime_version":       schema.StringAttribute{Description: "Gateway runtime version.", Computed: true},
			"runtime_configuration": schema.StringAttribute{Description: "Runtime configuration JSON object returned by Gateway Manager.", Computed: true},
			"status":                schema.StringAttribute{Description: "Cluster status.", Computed: true},
			"created_at":            schema.StringAttribute{Description: "When the cluster was created.", Computed: true},
			"updated_at":            schema.StringAttribute{Description: "When the cluster was last updated.", Computed: true},
			"last_mile_security":    schema.BoolAttribute{Description: "Whether the gateway uses TLS to the upstream.", Computed: true},
			"forward_ssl_session":   schema.BoolAttribute{Description: "Whether the gateway forwards the client TLS session.", Computed: true},
			"egress_enabled":        schema.BoolAttribute{Description: "Whether the in-cluster egress port is exposed.", Computed: true},
			"max_shard_replicas":    schema.Int64Attribute{Description: "Runtime Fabric replica cap. Empty for a private space or shared space.", Computed: true},
			"max_bg_shards":         schema.Int64Attribute{Description: "Runtime Fabric shard cap per business group. Empty for a private space or shared space.", Computed: true},
		},
	}
}

func (d *OmniGatewayClusterSingleDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	config, ok := req.ProviderData.(*client.Config)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Data Source Configure Type", fmt.Sprintf("Expected *client.Config, got: %T.", req.ProviderData))
		return
	}
	clusterClient, err := apimgmt.NewOmniGatewayClusterClient(config)
	if err != nil {
		resp.Diagnostics.AddError("Unable to Create Omni Gateway Cluster API Client", err.Error())
		return
	}
	d.client = clusterClient
}

func (d *OmniGatewayClusterSingleDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data OmniGatewayClusterSingleModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	orgID := data.OrganizationID.ValueString()
	if orgID == "" && d.client != nil {
		orgID = d.client.OrgID
	}
	cluster, err := d.client.GetOmniGatewayCluster(ctx, orgID, data.EnvironmentID.ValueString(), data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error reading managed Omni Gateway cluster", err.Error())
		return
	}
	runtime, err := canonicalClusterJSON(cluster.RuntimeConfiguration)
	if err != nil {
		resp.Diagnostics.AddError("Invalid runtime_configuration from API", err.Error())
		return
	}
	data.Name = types.StringValue(cluster.Name)
	data.Description = clusterStringOrNull(cluster.Description)
	if cluster.OrganizationID != "" {
		data.OrganizationID = types.StringValue(cluster.OrganizationID)
	} else {
		data.OrganizationID = types.StringValue(orgID)
	}
	data.TargetID = types.StringValue(cluster.TargetID)
	data.TargetName = clusterStringOrNull(cluster.TargetName)
	data.TargetType = clusterStringOrNull(cluster.TargetType)
	data.Region = clusterStringOrNull(cluster.Region)
	data.ReleaseChannel = types.StringValue(cluster.ReleaseChannel)
	data.RuntimeVersion = types.StringValue(cluster.RuntimeVersion)
	data.RuntimeConfiguration = types.StringValue(runtime)
	data.Status = clusterStringOrNull(cluster.Status)
	data.CreatedAt = clusterStringOrNull(cluster.Audit.Created.Date)
	data.UpdatedAt = clusterStringOrNull(cluster.Audit.Updated.Date)
	data.LastMileSecurity = types.BoolValue(cluster.Ingress.LastMileSecurity)
	data.ForwardSSLSession = types.BoolValue(cluster.Ingress.ForwardSSLSession)
	data.EgressEnabled = types.BoolValue(cluster.Egress.Enabled)
	if cluster.Scaling == nil {
		data.MaxShardReplicas = types.Int64Null()
		data.MaxBGShards = types.Int64Null()
	} else {
		data.MaxShardReplicas = types.Int64Value(int64(cluster.Scaling.MaxShardReplicas))
		data.MaxBGShards = types.Int64Value(int64(cluster.Scaling.MaxBGShards))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func canonicalClusterJSON(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "{}", nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}
