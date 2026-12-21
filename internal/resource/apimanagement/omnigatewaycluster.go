package apimanagement

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mulesoft/terraform-provider-anypoint/internal/client"
	apimgmt "github.com/mulesoft/terraform-provider-anypoint/internal/client/apimanagement"
)

var clusterNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,40}[a-z0-9]$`)

var (
	_ resource.Resource                   = &OmniGatewayClusterResource{}
	_ resource.ResourceWithConfigure      = &OmniGatewayClusterResource{}
	_ resource.ResourceWithImportState    = &OmniGatewayClusterResource{}
	_ resource.ResourceWithValidateConfig = &OmniGatewayClusterResource{}
)

// OmniGatewayClusterResource manages a Dynamic Omni Gateway cluster.
// It does not manage the sized anypoint_managed_omni_gateway resource, and it
// does not place API shards. API Manager does that when an API is deployed.
type OmniGatewayClusterResource struct {
	client *apimgmt.OmniGatewayClusterClient
}

// ClusterOrganizationModel selects business groups that may deploy to the cluster.
type ClusterOrganizationModel struct {
	Kind types.String `tfsdk:"kind"`
	ID   types.String `tfsdk:"id"`
}

// ClusterEnvironmentModel selects environments that may deploy to the cluster.
type ClusterEnvironmentModel struct {
	Kind types.String `tfsdk:"kind"`
	IDs  types.List   `tfsdk:"ids"`
}

// ClusterSharingRuleModel is one sharing rule.
type ClusterSharingRuleModel struct {
	Organizations ClusterOrganizationModel `tfsdk:"organizations"`
	Environments  ClusterEnvironmentModel  `tfsdk:"environments"`
}

// ClusterSharingModel is the cluster sharing policy.
type ClusterSharingModel struct {
	Rules []ClusterSharingRuleModel `tfsdk:"rules"`
}

// ClusterIngressModel holds the cluster TLS switches. There is no public URL.
type ClusterIngressModel struct {
	LastMileSecurity  types.Bool `tfsdk:"last_mile_security"`
	ForwardSSLSession types.Bool `tfsdk:"forward_ssl_session"`
}

// ClusterEgressModel exposes the in-cluster port used by connected APIs.
type ClusterEgressModel struct {
	Enabled types.Bool `tfsdk:"enabled"`
}

// ClusterScalingModel is required on a Runtime Fabric target.
type ClusterScalingModel struct {
	MaxShardReplicas types.Int64 `tfsdk:"max_shard_replicas"`
	MaxBGShards      types.Int64 `tfsdk:"max_bg_shards"`
}

// OmniGatewayClusterResourceModel is the Terraform state for a cluster.
type OmniGatewayClusterResourceModel struct {
	ID                   types.String         `tfsdk:"id"`
	Name                 types.String         `tfsdk:"name"`
	Description          types.String         `tfsdk:"description"`
	OrganizationID       types.String         `tfsdk:"organization_id"`
	EnvironmentID        types.String         `tfsdk:"environment_id"`
	TargetID             types.String         `tfsdk:"target_id"`
	TargetName           types.String         `tfsdk:"target_name"`
	TargetType           types.String         `tfsdk:"target_type"`
	Region               types.String         `tfsdk:"region"`
	ReleaseChannel       types.String         `tfsdk:"release_channel"`
	RuntimeVersion       types.String         `tfsdk:"runtime_version"`
	Ingress              *ClusterIngressModel `tfsdk:"ingress"`
	Egress               *ClusterEgressModel  `tfsdk:"egress"`
	RuntimeConfiguration types.String         `tfsdk:"runtime_configuration"`
	Sharing              *ClusterSharingModel `tfsdk:"sharing"`
	Scaling              *ClusterScalingModel `tfsdk:"scaling"`
	Status               types.String         `tfsdk:"status"`
	CreatedAt            types.String         `tfsdk:"created_at"`
	UpdatedAt            types.String         `tfsdk:"updated_at"`
}

// NewOmniGatewayClusterResource returns the cluster resource.
func NewOmniGatewayClusterResource() resource.Resource {
	return &OmniGatewayClusterResource{}
}

func (r *OmniGatewayClusterResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_managed_omni_gateway_cluster"
}

func (r *OmniGatewayClusterResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Dynamic Omni Gateway cluster. The platform adds shards when an API, LLM, or MCP instance is deployed onto the cluster. A cluster with no APIs has no gateways and stays RUNNING. This is separate from anypoint_managed_omni_gateway.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The cluster UUID.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				Description: "Cluster name. Unique in the organization and environment. Immutable after creation. " +
					"3–42 characters, starting with a letter, using lowercase letters, digits, and hyphens, and ending with a letter or digit.",
				Required: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					stringvalidator.RegexMatches(clusterNamePattern, "must be 3–42 characters, start with a letter, use only lowercase letters, digits, and hyphens, and end with a letter or digit"),
				},
			},
			"description": schema.StringAttribute{
				Description: "Optional description, up to 500 characters.",
				Optional:    true,
				Validators: []validator.String{
					stringvalidator.LengthAtMost(500),
				},
			},
			"organization_id": schema.StringAttribute{
				Description: "Organization that owns the cluster. Defaults to the provider organization.",
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplaceIfConfigured(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"environment_id": schema.StringAttribute{
				Description: "Environment that owns the cluster.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"target_id": schema.StringAttribute{
				Description: "Private space UUID, Runtime Fabric id, or shared-space slug such as cloudhub-us-east-2. Immutable after creation.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"target_name": schema.StringAttribute{
				Description: "Display name of the deployment target.",
				Computed:    true,
			},
			"target_type": schema.StringAttribute{
				Description: "Deployment target type: private-space, shared-space, or runtime-fabric.",
				Computed:    true,
			},
			"region": schema.StringAttribute{
				Description: "Region reported for the target, when the platform sends one.",
				Computed:    true,
			},
			"release_channel": schema.StringAttribute{
				Description: "Release channel. Valid values: lts, edge, dev.",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("lts"),
				Validators: []validator.String{
					stringvalidator.OneOf("lts", "edge", "dev"),
				},
			},
			"runtime_version": schema.StringAttribute{
				Description: "Gateway runtime version for every shard, for example 1.15.0. Log and trace forwarding work on 1.15 and later.",
				Required:    true,
			},
			"ingress": schema.SingleNestedAttribute{
				Description: "TLS switches for traffic that reaches a shard. The public hostname is chosen later, on the API instance, not on the cluster.",
				Required:    true,
				Attributes: map[string]schema.Attribute{
					"last_mile_security": schema.BoolAttribute{
						Description: "Whether the gateway uses TLS to the upstream.",
						Required:    true,
					},
					"forward_ssl_session": schema.BoolAttribute{
						Description: "Whether the gateway forwards the client TLS session.",
						Required:    true,
					},
				},
			},
			"egress": schema.SingleNestedAttribute{
				Description: "In-cluster connectivity for APIs consumed as connections.",
				Required:    true,
				Attributes: map[string]schema.Attribute{
					"enabled": schema.BoolAttribute{
						Description: "Exposes the in-cluster port used by APIs consumed as connections.",
						Required:    true,
					},
				},
			},
			"runtime_configuration": schema.StringAttribute{
				Description: "Gateway runtime configuration as a JSON object. Use jsonencode. " +
					"The object is open: newer gateway versions add fields and do not remove them. " +
					"Log and trace forwarding are honored on gateway 1.15 and later. " +
					"Keep connectionBufferLimits.global for 1.15, because GA customers may stay on that version.",
				Required: true,
			},
			"sharing": schema.SingleNestedAttribute{
				Description: "Which child business groups and environments can deploy API instances onto this cluster. The owner is always allowed.",
				Required:    true,
				Attributes: map[string]schema.Attribute{
					"rules": schema.ListNestedAttribute{
						Description: "Sharing rules. An empty list leaves the cluster available only to its owner.",
						Required:    true,
						NestedObject: schema.NestedAttributeObject{
							Attributes: map[string]schema.Attribute{
								"organizations": schema.SingleNestedAttribute{
									Description: "Business groups allowed by this rule.",
									Required:    true,
									Attributes: map[string]schema.Attribute{
										"kind": schema.StringAttribute{
											Description: "allChildren, or id.",
											Required:    true,
											Validators: []validator.String{
												stringvalidator.OneOf("allChildren", "id"),
											},
										},
										"id": schema.StringAttribute{
											Description: "Business group id. Required when kind is id.",
											Optional:    true,
										},
									},
								},
								"environments": schema.SingleNestedAttribute{
									Description: "Environments allowed by this rule.",
									Required:    true,
									Attributes: map[string]schema.Attribute{
										"kind": schema.StringAttribute{
											Description: "all, production, sandbox, or ids.",
											Required:    true,
											Validators: []validator.String{
												stringvalidator.OneOf("all", "production", "sandbox", "ids"),
											},
										},
										"ids": schema.ListAttribute{
											Description: "Environment ids. Required when kind is ids.",
											Optional:    true,
											ElementType: types.StringType,
										},
									},
								},
							},
						},
					},
				},
			},
			"scaling": schema.SingleNestedAttribute{
				Description: "Capacity controls. Required for a runtime-fabric target. Rejected for a private space or a shared space, so omit it there.",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"max_shard_replicas": schema.Int64Attribute{
						Description: "Maximum replicas of every shard. Shards autoscale from one replica up to this value.",
						Required:    true,
						Validators: []validator.Int64{
							int64validator.AtLeast(1),
						},
					},
					"max_bg_shards": schema.Int64Attribute{
						Description: "Maximum number of shards that can be created for a business group.",
						Required:    true,
						Validators: []validator.Int64{
							int64validator.AtLeast(1),
						},
					},
				},
			},
			"status": schema.StringAttribute{
				Description: "Cluster status. A cluster with no deployed APIs stays RUNNING.",
				Computed:    true,
			},
			"created_at": schema.StringAttribute{
				Description: "When the cluster was created.",
				Computed:    true,
			},
			"updated_at": schema.StringAttribute{
				Description: "When the cluster was last updated.",
				Computed:    true,
			},
		},
	}
}

func (r *OmniGatewayClusterResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	config, ok := req.ProviderData.(*client.Config)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *client.Config, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}
	clusterClient, err := apimgmt.NewOmniGatewayClusterClient(config)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Create Omni Gateway Cluster API Client",
			"An unexpected error occurred when creating the Omni Gateway cluster API client. "+
				"If the error is not clear, please contact the provider developers.\n\n"+
				"Anypoint Client Error: "+err.Error(),
		)
		return
	}
	r.client = clusterClient
}

func (r *OmniGatewayClusterResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var data OmniGatewayClusterResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !data.RuntimeConfiguration.IsNull() && !data.RuntimeConfiguration.IsUnknown() {
		if err := validateRuntimeConfiguration(data.RuntimeConfiguration.ValueString()); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("runtime_configuration"), "Invalid runtime_configuration", err.Error())
		}
	}
	if data.Sharing == nil {
		return
	}
	for i, rule := range data.Sharing.Rules {
		rulePath := path.Root("sharing").AtName("rules").AtListIndex(i)
		validateOrganizationSelector(rulePath.AtName("organizations"), rule.Organizations, resp)
		validateEnvironmentSelector(rulePath.AtName("environments"), rule.Environments, resp)
	}
}

func (r *OmniGatewayClusterResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data OmniGatewayClusterResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	orgID := r.orgID(data.OrganizationID)
	body, err := data.createRequest(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error building cluster request", err.Error())
		return
	}
	created, err := r.client.CreateOmniGatewayCluster(ctx, orgID, data.EnvironmentID.ValueString(), body)
	if err != nil {
		resp.Diagnostics.AddError("Error creating managed Omni Gateway cluster", err.Error())
		return
	}
	resp.Diagnostics.Append(flattenCluster(ctx, created, &data, data.RuntimeConfiguration.ValueString())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *OmniGatewayClusterResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data OmniGatewayClusterResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	orgID := r.orgID(data.OrganizationID)
	cluster, err := r.client.GetOmniGatewayCluster(ctx, orgID, data.EnvironmentID.ValueString(), data.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading managed Omni Gateway cluster", err.Error())
		return
	}
	resp.Diagnostics.Append(flattenCluster(ctx, cluster, &data, data.RuntimeConfiguration.ValueString())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *OmniGatewayClusterResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data OmniGatewayClusterResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	orgID := r.orgID(data.OrganizationID)
	body, err := data.updateRequest(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error building cluster update", err.Error())
		return
	}
	updated, err := r.client.UpdateOmniGatewayCluster(ctx, orgID, data.EnvironmentID.ValueString(), data.ID.ValueString(), body)
	if err != nil {
		resp.Diagnostics.AddError("Error updating managed Omni Gateway cluster", err.Error())
		return
	}
	resp.Diagnostics.Append(flattenCluster(ctx, updated, &data, data.RuntimeConfiguration.ValueString())...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *OmniGatewayClusterResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data OmniGatewayClusterResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	orgID := r.orgID(data.OrganizationID)
	if err := r.client.DeleteOmniGatewayCluster(ctx, orgID, data.EnvironmentID.ValueString(), data.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Error deleting managed Omni Gateway cluster", err.Error())
	}
}

// ImportState accepts environment_id/cluster_id or organization_id/environment_id/cluster_id.
func (r *OmniGatewayClusterResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	switch len(parts) {
	case 2:
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("environment_id"), parts[0])...)
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
	case 3:
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("organization_id"), parts[0])...)
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("environment_id"), parts[1])...)
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[2])...)
	default:
		resp.Diagnostics.AddError("Invalid import ID",
			"Expected format: environment_id/cluster_id or organization_id/environment_id/cluster_id")
	}
}

func (r *OmniGatewayClusterResource) orgID(configured types.String) string {
	if !configured.IsNull() && !configured.IsUnknown() && configured.ValueString() != "" {
		return configured.ValueString()
	}
	if r.client != nil {
		return r.client.OrgID
	}
	return ""
}

func validateRuntimeConfiguration(value string) error {
	var object map[string]json.RawMessage
	if err := json.Unmarshal([]byte(value), &object); err != nil {
		return fmt.Errorf("runtime_configuration must be a JSON object: %w", err)
	}
	return nil
}

func validateOrganizationSelector(attrPath path.Path, org ClusterOrganizationModel, resp *resource.ValidateConfigResponse) {
	if org.Kind.IsUnknown() || org.Kind.IsNull() {
		return
	}
	switch org.Kind.ValueString() {
	case "id":
		if org.ID.IsUnknown() {
			return
		}
		if org.ID.IsNull() || org.ID.ValueString() == "" {
			resp.Diagnostics.AddAttributeError(attrPath.AtName("id"), "Organization id is required", "Set organizations.id when organizations.kind is \"id\".")
		}
	case "allChildren":
		if !org.ID.IsNull() && !org.ID.IsUnknown() && org.ID.ValueString() != "" {
			resp.Diagnostics.AddAttributeError(attrPath.AtName("id"), "Organization id is not used", "Omit organizations.id when organizations.kind is \"allChildren\".")
		}
	}
}

func validateEnvironmentSelector(attrPath path.Path, env ClusterEnvironmentModel, resp *resource.ValidateConfigResponse) {
	if env.Kind.IsUnknown() || env.Kind.IsNull() {
		return
	}
	kind := env.Kind.ValueString()
	if kind == "ids" {
		if env.IDs.IsUnknown() {
			return
		}
		if env.IDs.IsNull() || len(env.IDs.Elements()) == 0 {
			resp.Diagnostics.AddAttributeError(attrPath.AtName("ids"), "Environment ids are required", "Set environments.ids when environments.kind is \"ids\".")
		}
		return
	}
	if !env.IDs.IsNull() && !env.IDs.IsUnknown() && len(env.IDs.Elements()) > 0 {
		resp.Diagnostics.AddAttributeError(attrPath.AtName("ids"), "Environment ids are not used", "Omit environments.ids unless environments.kind is \"ids\".")
	}
}

func (m OmniGatewayClusterResourceModel) createRequest(ctx context.Context) (*apimgmt.CreateOmniGatewayClusterRequest, error) {
	sharing, err := m.sharingRequest(ctx)
	if err != nil {
		return nil, err
	}
	req := &apimgmt.CreateOmniGatewayClusterRequest{
		Name:                 m.Name.ValueString(),
		TargetID:             m.TargetID.ValueString(),
		ReleaseChannel:       m.ReleaseChannel.ValueString(),
		RuntimeVersion:       m.RuntimeVersion.ValueString(),
		Ingress:              ingressRequest(m.Ingress),
		Egress:               egressRequest(m.Egress),
		RuntimeConfiguration: json.RawMessage(m.RuntimeConfiguration.ValueString()),
		Sharing:              sharing,
		Scaling:              scalingRequest(m.Scaling),
	}
	if !m.Description.IsNull() && !m.Description.IsUnknown() && m.Description.ValueString() != "" {
		req.Description = m.Description.ValueString()
	}
	return req, nil
}

func (m OmniGatewayClusterResourceModel) updateRequest(ctx context.Context) (*apimgmt.UpdateOmniGatewayClusterRequest, error) {
	sharing, err := m.sharingRequest(ctx)
	if err != nil {
		return nil, err
	}
	req := &apimgmt.UpdateOmniGatewayClusterRequest{
		ReleaseChannel:       m.ReleaseChannel.ValueString(),
		RuntimeVersion:       m.RuntimeVersion.ValueString(),
		Ingress:              ingressRequest(m.Ingress),
		Egress:               egressRequest(m.Egress),
		RuntimeConfiguration: json.RawMessage(m.RuntimeConfiguration.ValueString()),
		Sharing:              sharing,
		Scaling:              scalingRequest(m.Scaling),
	}
	if !m.Description.IsNull() && !m.Description.IsUnknown() && m.Description.ValueString() != "" {
		req.Description = m.Description.ValueString()
	}
	return req, nil
}

func (m OmniGatewayClusterResourceModel) sharingRequest(ctx context.Context) (apimgmt.ClusterSharing, error) {
	if m.Sharing == nil {
		return apimgmt.ClusterSharing{}, fmt.Errorf("sharing is required")
	}
	rules := make([]apimgmt.ClusterSharingRule, 0, len(m.Sharing.Rules))
	for _, rule := range m.Sharing.Rules {
		env := apimgmt.ClusterEnvironmentSelector{Kind: rule.Environments.Kind.ValueString()}
		if env.Kind == "ids" {
			var ids []string
			if diags := rule.Environments.IDs.ElementsAs(ctx, &ids, false); diags.HasError() {
				return apimgmt.ClusterSharing{}, fmt.Errorf("failed to read environment ids: %v", diags)
			}
			env.IDs = ids
		}
		org := apimgmt.ClusterOrganizationSelector{Kind: rule.Organizations.Kind.ValueString()}
		if org.Kind == "id" {
			org.ID = rule.Organizations.ID.ValueString()
		}
		rules = append(rules, apimgmt.ClusterSharingRule{Organizations: org, Environments: env})
	}
	return apimgmt.ClusterSharing{Rules: rules}, nil
}

func ingressRequest(ingress *ClusterIngressModel) apimgmt.ClusterIngress {
	if ingress == nil {
		return apimgmt.ClusterIngress{}
	}
	return apimgmt.ClusterIngress{
		LastMileSecurity:  ingress.LastMileSecurity.ValueBool(),
		ForwardSSLSession: ingress.ForwardSSLSession.ValueBool(),
	}
}

func egressRequest(egress *ClusterEgressModel) apimgmt.ClusterEgress {
	if egress == nil {
		return apimgmt.ClusterEgress{}
	}
	return apimgmt.ClusterEgress{Enabled: egress.Enabled.ValueBool()}
}

func scalingRequest(scaling *ClusterScalingModel) *apimgmt.ClusterScaling {
	if scaling == nil {
		return nil
	}
	return &apimgmt.ClusterScaling{
		MaxShardReplicas: int(scaling.MaxShardReplicas.ValueInt64()),
		MaxBGShards:      int(scaling.MaxBGShards.ValueInt64()),
	}
}

func flattenCluster(ctx context.Context, cluster *apimgmt.OmniGatewayCluster, data *OmniGatewayClusterResourceModel, keepRuntime string) diag.Diagnostics {
	var diags diag.Diagnostics
	data.ID = types.StringValue(cluster.ID)
	data.Name = types.StringValue(cluster.Name)
	if cluster.Description == "" {
		if !data.Description.IsNull() && !data.Description.IsUnknown() && data.Description.ValueString() == "" {
			data.Description = types.StringValue("")
		} else {
			data.Description = types.StringNull()
		}
	} else {
		data.Description = types.StringValue(cluster.Description)
	}
	if cluster.OrganizationID != "" {
		data.OrganizationID = types.StringValue(cluster.OrganizationID)
	}
	if cluster.EnvironmentID != "" {
		data.EnvironmentID = types.StringValue(cluster.EnvironmentID)
	}
	data.TargetID = types.StringValue(cluster.TargetID)
	data.TargetName = stringOrNull(cluster.TargetName)
	data.TargetType = stringOrNull(cluster.TargetType)
	data.Region = stringOrNull(cluster.Region)
	data.ReleaseChannel = types.StringValue(cluster.ReleaseChannel)
	data.RuntimeVersion = types.StringValue(cluster.RuntimeVersion)
	data.Ingress = &ClusterIngressModel{
		LastMileSecurity:  types.BoolValue(cluster.Ingress.LastMileSecurity),
		ForwardSSLSession: types.BoolValue(cluster.Ingress.ForwardSSLSession),
	}
	data.Egress = &ClusterEgressModel{Enabled: types.BoolValue(cluster.Egress.Enabled)}
	if jsonSemanticallyEqual(keepRuntime, cluster.RuntimeConfiguration) {
		data.RuntimeConfiguration = types.StringValue(keepRuntime)
	} else {
		canonical, err := canonicalJSON(cluster.RuntimeConfiguration)
		if err != nil {
			diags.AddError("Invalid runtime_configuration from API", err.Error())
			return diags
		}
		data.RuntimeConfiguration = types.StringValue(canonical)
	}
	sharing, shareDiags := flattenSharing(ctx, cluster.Sharing)
	diags.Append(shareDiags...)
	if diags.HasError() {
		return diags
	}
	data.Sharing = &sharing
	if cluster.Scaling == nil {
		data.Scaling = nil
	} else {
		data.Scaling = &ClusterScalingModel{
			MaxShardReplicas: types.Int64Value(int64(cluster.Scaling.MaxShardReplicas)),
			MaxBGShards:      types.Int64Value(int64(cluster.Scaling.MaxBGShards)),
		}
	}
	data.Status = stringOrNull(cluster.Status)
	data.CreatedAt = stringOrNull(cluster.Audit.Created.Date)
	data.UpdatedAt = stringOrNull(cluster.Audit.Updated.Date)
	return diags
}

func flattenSharing(ctx context.Context, sharing apimgmt.ClusterSharing) (ClusterSharingModel, diag.Diagnostics) {
	rules := make([]ClusterSharingRuleModel, 0, len(sharing.Rules))
	for _, rule := range sharing.Rules {
		var ids types.List
		if rule.Environments.Kind == "ids" {
			list, diags := types.ListValueFrom(ctx, types.StringType, rule.Environments.IDs)
			if diags.HasError() {
				return ClusterSharingModel{}, diags
			}
			ids = list
		} else {
			ids = types.ListNull(types.StringType)
		}
		orgID := types.StringNull()
		if rule.Organizations.Kind == "id" && rule.Organizations.ID != "" {
			orgID = types.StringValue(rule.Organizations.ID)
		}
		rules = append(rules, ClusterSharingRuleModel{
			Organizations: ClusterOrganizationModel{
				Kind: types.StringValue(rule.Organizations.Kind),
				ID:   orgID,
			},
			Environments: ClusterEnvironmentModel{
				Kind: types.StringValue(rule.Environments.Kind),
				IDs:  ids,
			},
		})
	}
	return ClusterSharingModel{Rules: rules}, nil
}

func stringOrNull(value string) types.String {
	if value == "" {
		return types.StringNull()
	}
	return types.StringValue(value)
}

func canonicalJSON(raw json.RawMessage) (string, error) {
	if len(bytesTrim(raw)) == 0 || string(raw) == "null" {
		return "{}", nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", err
	}
	if value == nil {
		return "{}", nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func jsonSemanticallyEqual(kept string, raw json.RawMessage) bool {
	if kept == "" {
		return false
	}
	left, err := canonicalJSON(json.RawMessage(kept))
	if err != nil {
		return false
	}
	right, err := canonicalJSON(raw)
	if err != nil {
		return false
	}
	return left == right
}

func bytesTrim(raw json.RawMessage) json.RawMessage {
	return json.RawMessage(strings.TrimSpace(string(raw)))
}
