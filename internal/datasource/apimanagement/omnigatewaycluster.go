package apimanagement

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mulesoft/terraform-provider-anypoint/internal/client"
	apimgmt "github.com/mulesoft/terraform-provider-anypoint/internal/client/apimanagement"
)

var (
	_ datasource.DataSource              = &OmniGatewayClusterDataSource{}
	_ datasource.DataSourceWithConfigure = &OmniGatewayClusterDataSource{}
)

// OmniGatewayClusterDataSource lists clusters owned by or shared with an environment.
type OmniGatewayClusterDataSource struct {
	client *apimgmt.OmniGatewayClusterClient
}

type OmniGatewayClusterDataSourceModel struct {
	ID             types.String                     `tfsdk:"id"`
	OrganizationID types.String                     `tfsdk:"organization_id"`
	EnvironmentID  types.String                     `tfsdk:"environment_id"`
	Clusters       []OmniGatewayClusterSummaryModel `tfsdk:"clusters"`
}

// OmniGatewayClusterSummaryModel is one row from the cluster list.
type OmniGatewayClusterSummaryModel struct {
	ID             types.String `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	Description    types.String `tfsdk:"description"`
	Status         types.String `tfsdk:"status"`
	TargetID       types.String `tfsdk:"target_id"`
	TargetType     types.String `tfsdk:"target_type"`
	RuntimeVersion types.String `tfsdk:"runtime_version"`
	ReleaseChannel types.String `tfsdk:"release_channel"`
}

// NewOmniGatewayClusterDataSource returns the cluster list data source.
func NewOmniGatewayClusterDataSource() datasource.DataSource {
	return &OmniGatewayClusterDataSource{}
}

func (d *OmniGatewayClusterDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_managed_omni_gateway_clusters"
}

func (d *OmniGatewayClusterDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists Dynamic Omni Gateway clusters owned by or shared with an environment.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "Composite identifier: organization_id/environment_id.",
				Computed:    true,
			},
			"organization_id": schema.StringAttribute{
				Description: "Organization to list from. Defaults to the provider organization.",
				Optional:    true,
				Computed:    true,
			},
			"environment_id": schema.StringAttribute{
				Description: "Environment to list from.",
				Required:    true,
			},
			"clusters": schema.ListNestedAttribute{
				Description: "Clusters owned by or shared with the environment.",
				Computed:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":              schema.StringAttribute{Description: "Cluster UUID.", Computed: true},
						"name":            schema.StringAttribute{Description: "Cluster name.", Computed: true},
						"description":     schema.StringAttribute{Description: "Cluster description.", Computed: true},
						"status":          schema.StringAttribute{Description: "Cluster status. A cluster with no APIs stays RUNNING.", Computed: true},
						"target_id":       schema.StringAttribute{Description: "Private space UUID, Runtime Fabric id, or shared-space slug.", Computed: true},
						"target_type":     schema.StringAttribute{Description: "private-space, shared-space, or runtime-fabric.", Computed: true},
						"runtime_version": schema.StringAttribute{Description: "Gateway runtime version.", Computed: true},
						"release_channel": schema.StringAttribute{Description: "Release channel.", Computed: true},
					},
				},
			},
		},
	}
}

func (d *OmniGatewayClusterDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *OmniGatewayClusterDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data OmniGatewayClusterDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	orgID := data.OrganizationID.ValueString()
	if orgID == "" && d.client != nil {
		orgID = d.client.OrgID
	}
	clusters, err := d.client.ListOmniGatewayClusters(ctx, orgID, data.EnvironmentID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error listing managed Omni Gateway clusters", err.Error())
		return
	}
	items := make([]OmniGatewayClusterSummaryModel, 0, len(clusters))
	for _, cluster := range clusters {
		items = append(items, OmniGatewayClusterSummaryModel{
			ID:             types.StringValue(cluster.ID),
			Name:           types.StringValue(cluster.Name),
			Description:    clusterStringOrNull(cluster.Description),
			Status:         clusterStringOrNull(cluster.Status),
			TargetID:       types.StringValue(cluster.TargetID),
			TargetType:     clusterStringOrNull(cluster.TargetType),
			RuntimeVersion: types.StringValue(cluster.RuntimeVersion),
			ReleaseChannel: types.StringValue(cluster.ReleaseChannel),
		})
	}
	data.ID = types.StringValue(orgID + "/" + data.EnvironmentID.ValueString())
	data.OrganizationID = types.StringValue(orgID)
	data.Clusters = items
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func clusterStringOrNull(value string) types.String {
	if value == "" {
		return types.StringNull()
	}
	return types.StringValue(value)
}
