package apimanagement

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/mulesoft/terraform-provider-anypoint/internal/client"
	"github.com/mulesoft/terraform-provider-anypoint/internal/client/apimanagement"
)

var (
	_ resource.Resource                   = &APIInstanceResource{}
	_ resource.ResourceWithConfigure      = &APIInstanceResource{}
	_ resource.ResourceWithImportState    = &APIInstanceResource{}
	_ resource.ResourceWithValidateConfig = &APIInstanceResource{}
	_ resource.ResourceWithModifyPlan     = &APIInstanceResource{}
)

type APIInstanceResource struct {
	client *apimanagement.APIInstanceClient
}

// --- Terraform State Models ---

type APIInstanceResourceModel struct {
	ID               types.String `tfsdk:"id"`
	OrganizationID   types.String `tfsdk:"organization_id"`
	EnvironmentID    types.String `tfsdk:"environment_id"`
	Technology       types.String `tfsdk:"technology"`
	ProviderID       types.String `tfsdk:"provider_id"`
	InstanceLabel    types.String `tfsdk:"instance_label"`
	ApprovalMethod   types.String `tfsdk:"approval_method"`
	Status           types.String `tfsdk:"status"`
	AssetID          types.String `tfsdk:"asset_id"`
	AssetVersion     types.String `tfsdk:"asset_version"`
	ProductVersion   types.String `tfsdk:"product_version"`
	ConsumerEndpoint types.String `tfsdk:"consumer_endpoint"`
	UpstreamURI      types.String `tfsdk:"upstream_uri"`

	GatewayID types.String `tfsdk:"gateway_id"`
	// OmniClusterID deploys this instance onto a cluster instead of a gateway.
	// Empty for every existing gateway deploy.
	OmniClusterID types.String `tfsdk:"omni_cluster_id"`

	Spec       *SpecModel   `tfsdk:"spec"`
	Endpoint   types.Object `tfsdk:"endpoint"`
	Deployment types.Object `tfsdk:"deployment"`
	Routing    types.List   `tfsdk:"routing"`
}

type SpecModel struct {
	AssetID types.String `tfsdk:"asset_id"`
	GroupID types.String `tfsdk:"group_id"`
	Version types.String `tfsdk:"version"`
}

type EndpointModel struct {
	DeploymentType  types.String `tfsdk:"deployment_type"`
	Type            types.String `tfsdk:"type"`
	BasePath        types.String `tfsdk:"base_path"`
	Port            types.Int64  `tfsdk:"port"`
	ResponseTimeout types.Int64  `tfsdk:"response_timeout"`
}

type DeploymentModel struct {
	EnvironmentID  types.String `tfsdk:"environment_id"`
	Type           types.String `tfsdk:"type"`
	ExpectedStatus types.String `tfsdk:"expected_status"`
	Overwrite      types.Bool   `tfsdk:"overwrite"`
	TargetID       types.String `tfsdk:"target_id"`
	TargetName     types.String `tfsdk:"target_name"`
	GatewayVersion types.String `tfsdk:"gateway_version"`
}

// endpointAttrTypes maps EndpointModel field names to their Terraform types.
// endpoint is Optional+Computed; when omitted from config with no prior state the
// framework marks the planned value as unknown. types.Object can hold an unknown
// value — *EndpointModel cannot, which causes a Value Conversion Error at apply.
var endpointAttrTypes = map[string]attr.Type{
	"deployment_type":  types.StringType,
	"type":             types.StringType,
	"base_path":        types.StringType,
	"port":             types.Int64Type,
	"response_timeout": types.Int64Type,
}

// endpointFromObject extracts an EndpointModel from a types.Object.
// Returns nil when the object is null or unknown.
func endpointFromObject(obj types.Object) *EndpointModel {
	if obj.IsNull() || obj.IsUnknown() {
		return nil
	}
	attrs := obj.Attributes()
	return &EndpointModel{
		DeploymentType:  attrs["deployment_type"].(types.String),
		Type:            attrs["type"].(types.String),
		BasePath:        attrs["base_path"].(types.String),
		Port:            attrs["port"].(types.Int64),
		ResponseTimeout: attrs["response_timeout"].(types.Int64),
	}
}

// endpointToObject converts an EndpointModel into a types.Object for state storage.
// Returns a null object when ep is nil.
func endpointToObject(ep *EndpointModel) types.Object {
	if ep == nil {
		return types.ObjectNull(endpointAttrTypes)
	}
	obj, diags := types.ObjectValue(endpointAttrTypes, map[string]attr.Value{
		"deployment_type":  ep.DeploymentType,
		"type":             ep.Type,
		"base_path":        ep.BasePath,
		"port":             ep.Port,
		"response_timeout": ep.ResponseTimeout,
	})
	if diags.HasError() {
		return types.ObjectNull(endpointAttrTypes)
	}
	return obj
}

// defaultProxyPort is the Omni/Flex Gateway listener port used when the endpoint
// does not specify one. The platform's "Add API" flow also defaults to 8081.
const defaultProxyPort int64 = 8081

// settleEndpointPort returns kept (the planned or prior-state endpoint that is
// restored into state) with an unknown or null port replaced by the port
// flattened from the API response, falling back to defaultProxyPort. Without
// this, a config that omits port (Optional+Computed, UseStateForUnknown) leaves
// port unknown after Create, and a state written before port existed keeps it
// null, so the first Update plans it unknown and fails the same way.
func settleEndpointPort(kept, fromAPI types.Object) types.Object {
	ep := endpointFromObject(kept)
	if ep == nil || (!ep.Port.IsUnknown() && !ep.Port.IsNull()) {
		return kept
	}
	ep.Port = types.Int64Value(defaultProxyPort)
	if api := endpointFromObject(fromAPI); api != nil && !api.Port.IsNull() && !api.Port.IsUnknown() {
		ep.Port = api.Port
	}
	return endpointToObject(ep)
}

// buildProxyURI constructs the Omni/Flex Gateway proxy URI the platform expects
// for an API instance: http://0.0.0.0:<port>/<base_path>. The port defaults to
// 8081 when the endpoint's port is null/unknown so that instances written before
// the port field existed (and configs that omit it) keep their historical URI.
// A leading slash on base_path is trimmed so callers can write "/my-api" or
// "my-api" interchangeably.
func buildProxyURI(ep *EndpointModel) string {
	port := defaultProxyPort
	if ep != nil && !ep.Port.IsNull() && !ep.Port.IsUnknown() {
		port = ep.Port.ValueInt64()
	}
	basePath := ""
	if ep != nil && !ep.BasePath.IsNull() && !ep.BasePath.IsUnknown() {
		basePath = strings.TrimPrefix(ep.BasePath.ValueString(), "/")
	}
	return fmt.Sprintf("http://0.0.0.0:%d/%s", port, basePath)
}

// parseProxyURI recovers the base_path and listener port from a proxy URI the
// platform returns (e.g. "http://0.0.0.0:8082/my-api"). It parses generically so
// that instances on any port — not just the legacy hardcoded 8081 — round-trip
// correctly. When the port cannot be determined it falls back to 8081. basePath
// is returned as a bare path with no leading slash (empty string for a root "/"
// listener), mirroring what buildProxyURI accepts.
func parseProxyURI(proxyURI string) (basePath string, port int64) {
	port = defaultProxyPort
	u, err := url.Parse(proxyURI)
	if err != nil {
		// Fall back to the legacy literal-prefix strip so a malformed but
		// 8081-shaped URI still yields a sensible base path.
		return strings.TrimPrefix(proxyURI, "http://0.0.0.0:8081/"), port
	}
	basePath = strings.TrimPrefix(u.Path, "/")
	if p := u.Port(); p != "" {
		if pi, e := strconv.ParseInt(p, 10, 64); e == nil {
			port = pi
		}
	}
	return basePath, port
}

// deploymentAttrTypes maps DeploymentModel field names to their Terraform types.
// This is required to represent deployment as types.Object (which handles unknown/null
// during plan for Computed attributes — *DeploymentModel cannot).
var deploymentAttrTypes = map[string]attr.Type{
	"environment_id":  types.StringType,
	"type":            types.StringType,
	"expected_status": types.StringType,
	"overwrite":       types.BoolType,
	"target_id":       types.StringType,
	"target_name":     types.StringType,
	"gateway_version": types.StringType,
}

// deploymentFromObject extracts a DeploymentModel from a types.Object.
// Returns nil when the object is null or unknown.
func deploymentFromObject(obj types.Object) *DeploymentModel {
	if obj.IsNull() || obj.IsUnknown() {
		return nil
	}
	attrs := obj.Attributes()
	return &DeploymentModel{
		EnvironmentID:  attrs["environment_id"].(types.String),
		Type:           attrs["type"].(types.String),
		ExpectedStatus: attrs["expected_status"].(types.String),
		Overwrite:      attrs["overwrite"].(types.Bool),
		TargetID:       attrs["target_id"].(types.String),
		TargetName:     attrs["target_name"].(types.String),
		GatewayVersion: attrs["gateway_version"].(types.String),
	}
}

// deploymentToObject converts a DeploymentModel into a types.Object for state storage.
// Returns a null object when dep is nil.
func deploymentToObject(dep *DeploymentModel) types.Object {
	if dep == nil {
		return types.ObjectNull(deploymentAttrTypes)
	}
	obj, diags := types.ObjectValue(deploymentAttrTypes, map[string]attr.Value{
		"environment_id":  dep.EnvironmentID,
		"type":            dep.Type,
		"expected_status": dep.ExpectedStatus,
		"overwrite":       dep.Overwrite,
		"target_id":       dep.TargetID,
		"target_name":     dep.TargetName,
		"gateway_version": dep.GatewayVersion,
	})
	if diags.HasError() {
		return types.ObjectNull(deploymentAttrTypes)
	}
	return obj
}

// mergeDeploymentObjects returns apiDep with any known (non-null, non-unknown)
// attributes from plannedDep applied on top. This prevents Computed sub-attributes
// that were unknown in the plan (e.g. environment_id) from surviving in state as
// unknown after apply — they are filled from the API response instead.
func mergeDeploymentObjects(apiDep, plannedDep types.Object) types.Object {
	if plannedDep.IsNull() || plannedDep.IsUnknown() {
		return apiDep
	}
	if apiDep.IsNull() || apiDep.IsUnknown() {
		return plannedDep
	}
	planned := deploymentFromObject(plannedDep)
	api := deploymentFromObject(apiDep)
	if planned == nil {
		return apiDep
	}
	if api == nil {
		return plannedDep
	}
	merged := *api
	if !planned.EnvironmentID.IsNull() && !planned.EnvironmentID.IsUnknown() {
		merged.EnvironmentID = planned.EnvironmentID
	}
	if !planned.Type.IsNull() && !planned.Type.IsUnknown() {
		merged.Type = planned.Type
	}
	if !planned.ExpectedStatus.IsNull() && !planned.ExpectedStatus.IsUnknown() {
		merged.ExpectedStatus = planned.ExpectedStatus
	}
	if !planned.Overwrite.IsNull() && !planned.Overwrite.IsUnknown() {
		merged.Overwrite = planned.Overwrite
	}
	if !planned.TargetID.IsNull() && !planned.TargetID.IsUnknown() {
		merged.TargetID = planned.TargetID
	}
	if !planned.TargetName.IsNull() && !planned.TargetName.IsUnknown() {
		merged.TargetName = planned.TargetName
	}
	if !planned.GatewayVersion.IsNull() && !planned.GatewayVersion.IsUnknown() {
		merged.GatewayVersion = planned.GatewayVersion
	}
	return deploymentToObject(&merged)
}

type RouteModel struct {
	Label     types.String `tfsdk:"label"`
	Rules     *RulesModel  `tfsdk:"rules"`
	Upstreams types.List   `tfsdk:"upstreams"`
}

type RulesModel struct {
	Methods types.String `tfsdk:"methods"`
	Path    types.String `tfsdk:"path"`
	Host    types.String `tfsdk:"host"`
	Headers types.Map    `tfsdk:"headers"`
}

type UpstreamModel struct {
	Weight       types.Int64  `tfsdk:"weight"`
	URI          types.String `tfsdk:"uri"`
	Label        types.String `tfsdk:"label"`
	TLSContextID types.String `tfsdk:"tls_context_id"`
}

func NewAPIInstanceResource() resource.Resource {
	return &APIInstanceResource{}
}

func (r *APIInstanceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_api_instance"
}

func (r *APIInstanceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an API instance in Anypoint API Manager. An API instance represents " +
			"an API specification deployed to a Omni Gateway target with routing rules and upstream backends.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The numeric identifier of the API instance (stored as string for Terraform compatibility).",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"organization_id": schema.StringAttribute{
				Description: "The organization ID. If not specified, uses the organization from provider credentials.",
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"environment_id": schema.StringAttribute{
				Description: "The environment ID where the API instance will be created.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"technology": schema.StringAttribute{
				Description: "The gateway technology. Only 'omniGateway' is currently supported.",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("omniGateway"),
				Validators: []validator.String{
					stringvalidator.OneOf("omniGateway"),
				},
			},
			"provider_id": schema.StringAttribute{
				Description: "The identity provider ID for the API.",
				Optional:    true,
			},
			"instance_label": schema.StringAttribute{
				Description: "A human-readable label for this API instance.",
				Optional:    true,
			},
			"approval_method": schema.StringAttribute{
				Description: "Client approval method. Valid values: 'manual'. Defaults to null (no approval required).",
				Optional:    true,
				Validators: []validator.String{
					stringvalidator.OneOf("manual"),
				},
			},
			"status": schema.StringAttribute{
				Description: "The current status of the API instance.",
				Computed:    true,
				// No UseStateForUnknown: the platform moves status on its own
				// (unregistered -> active once the gateway picks the API up), so
				// copying the prior value into an update plan makes the apply fail
				// with "inconsistent result" whenever it moved in between.
			},
			"asset_id": schema.StringAttribute{
				Description: "The Exchange asset ID (computed from API response).",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"asset_version": schema.StringAttribute{
				Description: "The Exchange asset version (computed from API response).",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"product_version": schema.StringAttribute{
				Description: "The product version (computed from API response).",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"spec": schema.SingleNestedAttribute{
				Description: "The Exchange asset specification backing this API instance. " +
					"Required when creating an instance; populated from state when importing.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.UseStateForUnknown(),
				},
				Attributes: map[string]schema.Attribute{
					"asset_id": schema.StringAttribute{
						Description: "The Exchange asset ID.",
						Required:    true,
					},
					"group_id": schema.StringAttribute{
						Description: "The Exchange group (organization) ID.",
						Required:    true,
					},
					"version": schema.StringAttribute{
						Description: "The asset version.",
						Required:    true,
					},
				},
			},
			"endpoint": schema.SingleNestedAttribute{
				Description: "Endpoint / proxy configuration for the API instance.",
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.UseStateForUnknown(),
				},
				Attributes: map[string]schema.Attribute{
					"deployment_type": schema.StringAttribute{
						Description: "Deployment type. Valid values: 'HY' (hybrid), 'CH' (CloudHub), 'RF' (Runtime Fabric).",
						Optional:    true,
						Computed:    true,
						Default:     stringdefault.StaticString("HY"),
						Validators: []validator.String{
							stringvalidator.OneOf("HY", "CH", "CH2", "RF"),
						},
					},
					"type": schema.StringAttribute{
						Description: "Endpoint protocol type. Valid values: 'http', 'rest', 'raml', 'wsdl', " +
							"'graphql', 'grpc', 'websocket'. The value must be compatible with the backing " +
							"Exchange asset's type — e.g. a 'graphql' Exchange asset requires endpoint type " +
							"'graphql', and a 'grpc-api' asset requires 'grpc'. Defaults to 'http'.",
						Optional: true,
						Computed: true,
						Default:  stringdefault.StaticString("http"),
						Validators: []validator.String{
							stringvalidator.OneOf("http", "rest", "raml", "wsdl", "graphql", "grpc", "websocket"),
						},
					},
					"base_path": schema.StringAttribute{
						Description: "API base path for the Omni Gateway proxy listener (e.g. 'my-api'). " +
							"The provider constructs the full proxy URI as http://0.0.0.0:<port>/<base_path> " +
							"(see 'port' for the listener port). A single gateway can host multiple API " +
							"instances either on distinct ports or on the same port under distinct, non-root " +
							"base paths; a base path of '/' is a catch-all that monopolizes the whole port.",
						Optional: true,
					},
					"port": schema.Int64Attribute{
						Description: "Listener port for the Omni/Flex Gateway proxy (the port in the constructed " +
							"proxy URI http://0.0.0.0:<port>/<base_path>). Defaults to 8081. Set a distinct " +
							"port to host multiple API instances on the same gateway without sharing a base path. " +
							"Omitting it on an existing instance keeps whatever port that instance is already using.",
						Optional: true,
						Computed: true,
						PlanModifiers: []planmodifier.Int64{
							// Deliberately NOT a static Default of 8081, for the same reason
							// anypoint_mcp_bridge's port is not: a Default wins over prior state
							// whenever the config omits the attribute. `port` is NEW, so no
							// existing config can mention it — every upgraded instance would
							// plan <live port> -> 8081 and the apply would PATCH the proxy URI,
							// silently moving a production listener off its port.
							// UseStateForUnknown makes "omitted" mean "leave it alone"; new
							// instances still land on 8081 because buildProxyURI and
							// flattenInstance both fall back to defaultProxyPort.
							int64planmodifier.UseStateForUnknown(),
						},
					},
					"response_timeout": schema.Int64Attribute{
						Description: "Response timeout in milliseconds.",
						Optional:    true,
					},
				},
			},
			"consumer_endpoint": schema.StringAttribute{
				Description: "Consumer-facing endpoint URI (the public URL clients use to reach the API). Maps to top-level endpointUri in the API.",
				Optional:    true,
			},
			"upstream_uri": schema.StringAttribute{
				Description: "**Deprecated.** Shorthand for a single-upstream routing configuration. " +
					"When set, the provider constructs routing as [{upstreams: [{weight: 100, uri: <value>}]}]. " +
					"Mutually exclusive with the 'routing' block. " +
					"Use the 'routing' block instead — it supports TLS, labels, multiple upstreams, and weighted routing. " +
					"This field will be removed in the next major version.",
				Optional:           true,
				DeprecationMessage: "upstream_uri is deprecated and will be removed in the next major version. Use the 'routing' block instead: routing = [{ upstreams = [{ uri = \"<value>\" }] }]. The routing block also supports TLS via tls_context_id, multiple upstreams, weights, and per-route rules.",
			},
			"gateway_id": schema.StringAttribute{
				Description: "The Omni Gateway UUID. When provided, the deployment block is auto-populated " +
					"by fetching gateway details (target_id, target_name, gateway_version) from the Gateway Manager API. " +
					"Mutually exclusive with omni_cluster_id and with specifying a full deployment block.",
				Optional: true,
			},
			"omni_cluster_id": schema.StringAttribute{
				Description: "Dynamic Omni Gateway cluster UUID. When set, the instance is deployed onto that cluster: " +
					"the request sends deployment.omniClusterId and does not send targetId. " +
					"Leave this empty to keep deploying to a gateway with gateway_id. " +
					"Mutually exclusive with gateway_id and deployment.target_id.",
				Optional: true,
			},
			"deployment": schema.SingleNestedAttribute{
				Description: "Deployment target configuration. Auto-populated when gateway_id is set.",
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.UseStateForUnknown(),
				},
				Attributes: map[string]schema.Attribute{
					"environment_id": schema.StringAttribute{
						Description: "The environment ID for deployment (usually matches the top-level environment_id).",
						Optional:    true,
						Computed:    true,
					},
					"type": schema.StringAttribute{
						Description: "Deployment type. Valid values: 'HY', 'CH', 'RF'.",
						Optional:    true,
						Computed:    true,
						Default:     stringdefault.StaticString("HY"),
					},
					"expected_status": schema.StringAttribute{
						Description: "Expected deployment status. Valid values: 'deployed', 'undeployed'.",
						Optional:    true,
						Computed:    true,
						Default:     stringdefault.StaticString("deployed"),
					},
					"overwrite": schema.BoolAttribute{
						Description: "Whether to overwrite an existing deployment.",
						Optional:    true,
					},
					"target_id": schema.StringAttribute{
						Description: "The target gateway ID to deploy to.",
						Optional:    true,
						Computed:    true,
					},
					"target_name": schema.StringAttribute{
						Description: "The target gateway name.",
						Optional:    true,
						Computed:    true,
					},
					"gateway_version": schema.StringAttribute{
						Description: "The Omni Gateway runtime version.",
						Optional:    true,
						Computed:    true,
					},
				},
			},
			"routing": schema.ListNestedAttribute{
				Description: "Routing rules with weighted upstream backends.",
				Optional:    true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"label": schema.StringAttribute{
							Description: "A label for this route.",
							Optional:    true,
						},
						"rules": schema.SingleNestedAttribute{
							Description: "Match conditions for this route (methods, path, headers).",
							Optional:    true,
							Attributes: map[string]schema.Attribute{
								"methods": schema.StringAttribute{
									Description: "Pipe-separated HTTP methods (e.g. 'GET', 'POST|PUT').",
									Optional:    true,
								},
								"path": schema.StringAttribute{
									Description: "URL path pattern to match (e.g. '/api/*').",
									Optional:    true,
								},
								"host": schema.StringAttribute{
									Description: "Host header value to match.",
									Optional:    true,
								},
								"headers": schema.MapAttribute{
									Description: "Header key-value pairs to match.",
									Optional:    true,
									ElementType: types.StringType,
								},
							},
						},
						"upstreams": schema.ListNestedAttribute{
							Description: "Weighted upstream backends for this route.",
							Required:    true,
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"weight": schema.Int64Attribute{
										Description: "Traffic weight percentage (0-100). Weights across upstreams should sum to 100. Defaults to 100.",
										Optional:    true,
										Computed:    true,
										Default:     int64default.StaticInt64(100),
									},
									"uri": schema.StringAttribute{
										Description: "The upstream backend URI. Required when creating; omit only for label-based Flex Gateway upstreams.",
										Optional:    true,
									},
									"label": schema.StringAttribute{
										Description: "A label for this upstream.",
										Optional:    true,
									},
									"tls_context_id": schema.StringAttribute{
										Description: "TLS context for upstream connections. Format: 'secretGroupId/tlsContextId'.",
										Optional:    true,
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (r *APIInstanceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	config, ok := req.ProviderData.(*client.Config)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *client.Config, got: %T.", req.ProviderData),
		)
		return
	}

	apiClient, err := apimanagement.NewAPIInstanceClient(config)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Create API Instance Client",
			"An unexpected error occurred when creating the API Instance client.\n\n"+
				"Anypoint Client Error: "+err.Error(),
		)
		return
	}

	r.client = apiClient
}

func (r *APIInstanceResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var data APIInstanceResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tech := data.Technology.ValueString()
	if tech == "" {
		tech = "omniGateway"
	}
	if tech == "omniGateway" {
		if ep := endpointFromObject(data.Endpoint); ep != nil {
			if !ep.ResponseTimeout.IsNull() && !ep.ResponseTimeout.IsUnknown() {
				resp.Diagnostics.AddAttributeError(
					path.Root("endpoint").AtName("response_timeout"),
					"Invalid attribute for technology",
					"'response_timeout' is not supported for technology 'omniGateway'.",
				)
			}
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}

	hasUpstreamURI := !data.UpstreamURI.IsNull() && !data.UpstreamURI.IsUnknown()
	hasRouting := !data.Routing.IsNull() && !data.Routing.IsUnknown()

	if hasUpstreamURI && hasRouting {
		resp.Diagnostics.AddError(
			"Conflicting configuration",
			"'upstream_uri' and 'routing' are mutually exclusive. Use 'upstream_uri' for simple single-upstream routing, or 'routing' for advanced multi-route/multi-upstream configuration.",
		)
		return
	}

	clusterID := configuredString(data.OmniClusterID)
	gatewayID := configuredString(data.GatewayID)
	if clusterID != "" && gatewayID != "" {
		resp.Diagnostics.AddError(
			"Conflicting configuration",
			"'gateway_id' and 'omni_cluster_id' are mutually exclusive. Set gateway_id to deploy onto a gateway, or omni_cluster_id to deploy onto a cluster.",
		)
		return
	}
	if clusterID != "" {
		if dep := deploymentFromObject(data.Deployment); dep != nil && configuredString(dep.TargetID) != "" {
			resp.Diagnostics.AddAttributeError(
				path.Root("deployment").AtName("target_id"),
				"Conflicting configuration",
				"'deployment.target_id' and 'omni_cluster_id' cannot both be set. A cluster deploy does not send targetId.",
			)
		}
	}

	if !hasRouting {
		return
	}

	var routes []RouteModel
	resp.Diagnostics.Append(data.Routing.ElementsAs(ctx, &routes, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	for i, route := range routes {
		if route.Upstreams.IsNull() || route.Upstreams.IsUnknown() {
			continue
		}

		var upstreams []UpstreamModel
		resp.Diagnostics.Append(route.Upstreams.ElementsAs(ctx, &upstreams, false)...)
		if resp.Diagnostics.HasError() {
			return
		}

		for j, us := range upstreams {
			if (us.URI.IsNull() || us.URI.ValueString() == "") &&
				(us.Label.IsNull() || us.Label.ValueString() == "") {
				routeLabel := fmt.Sprintf("routing[%d].upstreams[%d]", i, j)
				resp.Diagnostics.AddError(
					"Invalid upstream",
					fmt.Sprintf("%s: at least one of 'uri' or 'label' must be set.", routeLabel),
				)
			}
		}

	}
}

// --- CRUD ---

func (r *APIInstanceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data APIInstanceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	orgID := data.OrganizationID.ValueString()
	if orgID == "" {
		orgID = r.client.OrgID
	}
	envID := data.EnvironmentID.ValueString()

	if configuredString(data.OmniClusterID) == "" && !data.GatewayID.IsNull() && !data.GatewayID.IsUnknown() && (data.Deployment.IsNull() || data.Deployment.IsUnknown()) {
		dep, err := r.resolveGatewayDeployment(ctx, orgID, envID, data.GatewayID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Error resolving gateway_id", err.Error())
			return
		}
		data.Deployment = deploymentToObject(&DeploymentModel{
			EnvironmentID:  types.StringValue(dep.EnvironmentID),
			Type:           types.StringValue(dep.Type),
			ExpectedStatus: types.StringValue(dep.ExpectedStatus),
			Overwrite:      types.BoolValue(false),
			TargetID:       types.StringValue(dep.TargetID),
			TargetName:     types.StringValue(dep.TargetName),
			GatewayVersion: types.StringValue(dep.GatewayVersion),
		})
	}

	r.ensureClusterDeployment(&data, envID)
	createReq := r.expandCreateRequest(ctx, data)

	instance, err := r.client.CreateAPIInstance(ctx, orgID, envID, createReq)
	if err != nil {
		resp.Diagnostics.AddError("Error creating API instance", "Could not create API instance: "+err.Error())
		return
	}

	gatewayID := data.GatewayID
	plannedClusterID := data.OmniClusterID
	plannedRouting := data.Routing
	plannedEndpoint := data.Endpoint
	plannedDeployment := data.Deployment
	plannedConsumerEndpoint := data.ConsumerEndpoint
	plannedUpstreamURI := data.UpstreamURI
	r.flattenInstance(ctx, instance, &data, orgID, envID)
	data.GatewayID = gatewayID
	data.OmniClusterID = keepOmniClusterID(data.OmniClusterID, plannedClusterID)
	if !plannedUpstreamURI.IsNull() && !plannedUpstreamURI.IsUnknown() {
		data.UpstreamURI = plannedUpstreamURI
		data.Routing = types.ListNull(data.Routing.ElementType(ctx))
	} else if !plannedRouting.IsNull() {
		data.Routing = plannedRouting
	}
	if !plannedEndpoint.IsNull() && !plannedEndpoint.IsUnknown() {
		data.Endpoint = settleEndpointPort(plannedEndpoint, data.Endpoint)
	}
	data.Deployment = mergeDeploymentObjects(data.Deployment, plannedDeployment)
	if !plannedConsumerEndpoint.IsNull() && !plannedConsumerEndpoint.IsUnknown() {
		data.ConsumerEndpoint = plannedConsumerEndpoint
	}
	tflog.Trace(ctx, "created API instance", map[string]interface{}{"id": instance.ID})
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *APIInstanceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data APIInstanceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	orgID := data.OrganizationID.ValueString()
	if orgID == "" {
		orgID = r.client.OrgID
	}
	envID := data.EnvironmentID.ValueString()

	apiID, err := strconv.Atoi(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid API Instance ID", "Could not parse API instance ID as integer: "+data.ID.ValueString())
		return
	}

	instance, err := r.client.GetAPIInstance(ctx, orgID, envID, apiID)
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading API instance", "Could not read API instance ID "+data.ID.ValueString()+": "+err.Error())
		return
	}

	// Snapshot user-managed fields before overwriting with API response.
	// The Anypoint Platform may silently modify routing upstreams, endpoint
	// details, or deployment fields after creation. If we let those API-side
	// changes propagate into state, Terraform will generate a spurious diff
	// and attempt an update that often fails (e.g. "upstream uri is mandatory").
	// User-managed fields are owned exclusively by Terraform config/state.
	gatewayID := data.GatewayID
	priorClusterID := data.OmniClusterID
	existingRouting := data.Routing
	existingEndpoint := data.Endpoint
	existingDeployment := data.Deployment

	// On the import path, existingRouting is null so we have no prior URI data.
	// Fetch the upstreams endpoint to enrich the instance routing with label+uri
	// before flattening, so state is fully populated after import.
	isImportPath := existingRouting.IsNull() || existingRouting.IsUnknown()
	if isImportPath && len(instance.Routing) > 0 {
		r.enrichInstanceRouting(ctx, instance, orgID, envID, apiID)
	}

	r.flattenInstance(ctx, instance, &data, orgID, envID)
	data.OmniClusterID = keepOmniClusterID(data.OmniClusterID, priorClusterID)

	// Restore user-managed fields from state.
	// On the import path gateway_id is absent from state; derive it from deployment.target_id
	// so the generated config is immediately usable without manual fixup.
	if !gatewayID.IsNull() && !gatewayID.IsUnknown() {
		data.GatewayID = gatewayID
	} else if dep := deploymentFromObject(data.Deployment); dep != nil && dep.TargetID.ValueString() != "" {
		data.GatewayID = dep.TargetID
	} else {
		data.GatewayID = gatewayID
	}
	if !data.UpstreamURI.IsNull() && !data.UpstreamURI.IsUnknown() {
		data.Routing = types.ListNull(data.Routing.ElementType(ctx))
	} else if !existingRouting.IsNull() && !existingRouting.IsUnknown() {
		data.Routing = existingRouting
	}
	if !existingEndpoint.IsNull() && !existingEndpoint.IsUnknown() {
		data.Endpoint = settleEndpointPort(existingEndpoint, data.Endpoint)
	}
	data.Deployment = mergeDeploymentObjects(data.Deployment, existingDeployment)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// ModifyPlan adjusts the plan to mark computed fields as Unknown when their
// dependencies change, ensuring Terraform's consistency checks pass.
func (r *APIInstanceResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// Nothing to do on destroy.
	if req.Plan.Raw.IsNull() {
		return
	}

	// Nothing to do on create (state is null).
	if req.State.Raw.IsNull() {
		return
	}

	var plan, state APIInstanceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// When spec.version changes, mark asset_version as Unknown so Terraform knows
	// it will be recomputed. Without this, the provider gets "inconsistent result
	// after apply" errors because the plan said asset_version="1.0.0" but after
	// PATCH it became "1.0.1" (W-23307847).
	stateVersion := ""
	planVersion := ""
	if state.Spec != nil && !state.Spec.Version.IsNull() && !state.Spec.Version.IsUnknown() {
		stateVersion = state.Spec.Version.ValueString()
	}
	if plan.Spec != nil && !plan.Spec.Version.IsNull() && !plan.Spec.Version.IsUnknown() {
		planVersion = plan.Spec.Version.ValueString()
	}

	if stateVersion != planVersion && planVersion != "" {
		// Version is changing — mark asset_version as Unknown so Terraform
		// expects it to be recomputed during apply.
		plan.AssetVersion = types.StringUnknown()
		resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
	}
	keepStatusWhenNoOp(ctx, req, resp)
}

// keepStatusWhenNoOp restores the prior status when that turns the plan into a
// true no-op. status has no UseStateForUnknown (the platform moves it on its own),
// so whenever the framework marks computed attributes unknown, e.g. because core
// proposes null for an omitted deployment block, status alone stays unknown and
// the plan never settles. Restoring it only when plan == state means no Update
// runs, so there is no apply result for it to be inconsistent with.
func keepStatusWhenNoOp(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if resp.Diagnostics.HasError() {
		return
	}
	statusPath := path.Root("status")
	var planned, prior types.String
	resp.Diagnostics.Append(resp.Plan.GetAttribute(ctx, statusPath, &planned)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, statusPath, &prior)...)
	if resp.Diagnostics.HasError() || !planned.IsUnknown() {
		return
	}
	probe := tfsdk.Plan{Schema: resp.Plan.Schema, Raw: resp.Plan.Raw.Copy()}
	if diags := probe.SetAttribute(ctx, statusPath, prior); diags.HasError() {
		return
	}
	if probe.Raw.Equal(req.State.Raw) {
		resp.Plan = probe
	}
}

func (r *APIInstanceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state APIInstanceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	orgID := state.OrganizationID.ValueString()
	if orgID == "" {
		orgID = r.client.OrgID
	}
	envID := state.EnvironmentID.ValueString()

	apiID, err := strconv.Atoi(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid API Instance ID", "Could not parse API instance ID: "+state.ID.ValueString())
		return
	}

	// Validate immutable fields: assetId and groupId cannot be changed via PATCH.
	// These require resource replacement (destroy + recreate).
	if state.Spec != nil && plan.Spec != nil {
		if !state.Spec.AssetID.Equal(plan.Spec.AssetID) {
			resp.Diagnostics.AddError(
				"Immutable Attribute Changed",
				"Attribute 'spec.asset_id' cannot be changed after creation (API Manager does not support this operation). "+
					"To change the asset ID, destroy and recreate the resource with the new value.",
			)
			return
		}
		if !state.Spec.GroupID.Equal(plan.Spec.GroupID) {
			resp.Diagnostics.AddError(
				"Immutable Attribute Changed",
				"Attribute 'spec.group_id' cannot be changed after creation (API Manager does not support this operation). "+
					"To change the group ID, destroy and recreate the resource with the new value.",
			)
			return
		}
	}

	if configuredString(plan.OmniClusterID) == "" && !plan.GatewayID.IsNull() && !plan.GatewayID.IsUnknown() && (plan.Deployment.IsNull() || plan.Deployment.IsUnknown()) {
		var dep *apimanagement.APIInstanceDeployment
		dep, err = r.resolveGatewayDeployment(ctx, orgID, envID, plan.GatewayID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Error resolving gateway_id", err.Error())
			return
		}
		plan.Deployment = deploymentToObject(&DeploymentModel{
			EnvironmentID:  types.StringValue(dep.EnvironmentID),
			Type:           types.StringValue(dep.Type),
			ExpectedStatus: types.StringValue(dep.ExpectedStatus),
			Overwrite:      types.BoolValue(false),
			TargetID:       types.StringValue(dep.TargetID),
			TargetName:     types.StringValue(dep.TargetName),
			GatewayVersion: types.StringValue(dep.GatewayVersion),
		})
	}

	r.ensureClusterDeployment(&plan, envID)
	updateReq := r.expandUpdateRequest(ctx, plan)

	// The PATCH endpoint requires routing[].upstreams[] to be strict {id, weight}
	// references. Inline new upstreams (with uri/label/tls) are rejected on PATCH
	// even though Create accepts them. So when the plan introduces upstreams that
	// don't exist server-side yet, we register them in two steps:
	//   1. Pre-PATCH: extend the catalog with new {label, uri, tls} entries (no id);
	//      keep the server's current routing untouched so the request validates.
	//   2. Re-list upstreams to learn the server-assigned ids.
	//   3. Main PATCH below: routing as id refs + catalog with all ids resolved.
	if err = r.registerNewUpstreams(ctx, plan, orgID, envID, apiID); err != nil {
		resp.Diagnostics.AddError("Error registering new upstreams", err.Error())
		return
	}

	if existingUpstreams, listErr := r.client.ListUpstreams(ctx, orgID, envID, apiID); listErr == nil {
		routing, catalog := r.buildUpdateRoutingAndCatalog(ctx, plan, existingUpstreams)
		updateReq.Routing = routing
		updateReq.Upstreams = catalog
	}

	_, err = r.client.UpdateAPIInstance(ctx, orgID, envID, apiID, updateReq)
	if err != nil {
		resp.Diagnostics.AddError("Error updating API instance", "Could not update API instance: "+err.Error())
		return
	}

	// The PATCH response is a partial object missing computed fields (assetId, status, etc.).
	// Re-fetch the full instance so flattenInstance has complete data.
	var instance *apimanagement.APIInstance
	instance, err = r.client.GetAPIInstance(ctx, orgID, envID, apiID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading API instance after update", "Could not read API instance: "+err.Error())
		return
	}

	gatewayID := plan.GatewayID
	plannedClusterID := plan.OmniClusterID
	plannedRouting := plan.Routing
	plannedEndpoint := plan.Endpoint
	plannedDeployment := plan.Deployment
	plannedUpstreamURI := plan.UpstreamURI
	r.flattenInstance(ctx, instance, &plan, orgID, envID)
	plan.GatewayID = gatewayID
	plan.OmniClusterID = keepOmniClusterID(plan.OmniClusterID, plannedClusterID)
	if !plannedUpstreamURI.IsNull() && !plannedUpstreamURI.IsUnknown() {
		plan.UpstreamURI = plannedUpstreamURI
		plan.Routing = types.ListNull(plan.Routing.ElementType(ctx))
	} else if !plannedRouting.IsNull() {
		plan.Routing = plannedRouting
	}
	if !plannedEndpoint.IsNull() && !plannedEndpoint.IsUnknown() {
		plan.Endpoint = settleEndpointPort(plannedEndpoint, plan.Endpoint)
	}
	// Same as Create/Read: known planned deployment values win over the live GET,
	// otherwise a value the platform fills in later (gateway_version "" -> "1.14.4")
	// makes the first Update fail with "inconsistent result after apply".
	plan.Deployment = mergeDeploymentObjects(plan.Deployment, plannedDeployment)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *APIInstanceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data APIInstanceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	orgID := data.OrganizationID.ValueString()
	if orgID == "" {
		orgID = r.client.OrgID
	}
	envID := data.EnvironmentID.ValueString()

	apiID, err := strconv.Atoi(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid API Instance ID", "Could not parse API instance ID: "+data.ID.ValueString())
		return
	}

	if err := r.client.DeleteAPIInstance(ctx, orgID, envID, apiID); err != nil {
		resp.Diagnostics.AddError("Error deleting API instance", "Could not delete API instance: "+err.Error())
	}
}

// ImportState supports two import ID formats:
//   - "<environmentID>/<apiInstanceID>"                   — falls back to root org (backwards compatible)
//   - "<organizationID>/<environmentID>/<apiInstanceID>"  — required when the instance lives in a sub-org
func (r *APIInstanceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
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
			"Expected format: environment_id/api_instance_id or organization_id/environment_id/api_instance_id")
	}
}

// --- Helpers ---

func configuredString(value types.String) string {
	if value.IsNull() || value.IsUnknown() {
		return ""
	}
	return value.ValueString()
}

// keepOmniClusterID prefers the value the API returned. When the API omits it,
// the value from config or prior state is kept so a gateway deploy is not
// rewritten and a cluster deploy does not drift.
func keepOmniClusterID(fromAPI, preferred types.String) types.String {
	if configuredString(fromAPI) != "" {
		return fromAPI
	}
	if configuredString(preferred) != "" {
		return preferred
	}
	return types.StringNull()
}

// ensureClusterDeployment builds the deployment block for a cluster without
// calling the gateway lookup. target_id is cleared so it is not sent.
func (r *APIInstanceResource) ensureClusterDeployment(data *APIInstanceResourceModel, envID string) {
	if configuredString(data.OmniClusterID) == "" {
		return
	}
	dep := deploymentFromObject(data.Deployment)
	if dep == nil {
		dep = &DeploymentModel{
			EnvironmentID:  types.StringValue(envID),
			Type:           types.StringValue("HY"),
			ExpectedStatus: types.StringValue("deployed"),
			Overwrite:      types.BoolValue(false),
		}
	}
	dep.TargetID = types.StringNull()
	dep.TargetName = types.StringNull()
	dep.GatewayVersion = types.StringNull()
	if configuredString(dep.EnvironmentID) == "" {
		dep.EnvironmentID = types.StringValue(envID)
	}
	if configuredString(dep.Type) == "" {
		dep.Type = types.StringValue("HY")
	}
	if configuredString(dep.ExpectedStatus) == "" {
		dep.ExpectedStatus = types.StringValue("deployed")
	}
	data.Deployment = deploymentToObject(dep)
}

// applyOmniClusterDeployment sends omniClusterId and drops the gateway target
// fields. A gateway deploy leaves clusterID empty and is unchanged.
func applyOmniClusterDeployment(dep *apimanagement.APIInstanceDeployment, clusterID string) {
	if dep == nil || clusterID == "" {
		return
	}
	dep.OmniClusterID = clusterID
	dep.TargetID = ""
	dep.TargetName = ""
	dep.GatewayVersion = ""
}

// resolveGatewayDeployment fetches gateway details and builds a deployment payload.
func (r *APIInstanceResource) resolveGatewayDeployment(ctx context.Context, orgID, envID, gatewayID string) (*apimanagement.APIInstanceDeployment, error) {
	gw, err := r.client.GetGatewayInfo(ctx, orgID, envID, gatewayID)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve gateway_id %s: %w", gatewayID, err)
	}
	return &apimanagement.APIInstanceDeployment{
		EnvironmentID:  envID,
		Type:           "HY",
		ExpectedStatus: "deployed",
		TargetID:       gw.ID,
		TargetName:     gw.Name,
		GatewayVersion: gw.RuntimeVersion,
	}, nil
}

func technologyToAPI(t string) string {
	if t == "omniGateway" {
		return "flexGateway"
	}
	return t
}

func technologyFromAPI(t string) string {
	if t == "flexGateway" {
		return "omniGateway"
	}
	return t
}

func (r *APIInstanceResource) expandCreateRequest(ctx context.Context, data APIInstanceResourceModel) *apimanagement.CreateAPIInstanceRequest {
	req := &apimanagement.CreateAPIInstanceRequest{
		Technology: technologyToAPI(data.Technology.ValueString()),
	}

	if !data.ProviderID.IsNull() && !data.ProviderID.IsUnknown() {
		pid := data.ProviderID.ValueString()
		req.ProviderID = &pid
	}
	if !data.InstanceLabel.IsNull() && !data.InstanceLabel.IsUnknown() {
		req.InstanceLabel = data.InstanceLabel.ValueString()
	}
	if !data.ApprovalMethod.IsNull() && !data.ApprovalMethod.IsUnknown() {
		am := data.ApprovalMethod.ValueString()
		req.ApprovalMethod = &am
	}

	if data.Spec != nil {
		req.Spec = &apimanagement.APIInstanceSpec{
			AssetID: data.Spec.AssetID.ValueString(),
			GroupID: data.Spec.GroupID.ValueString(),
			Version: data.Spec.Version.ValueString(),
		}
	}

	if ep := endpointFromObject(data.Endpoint); ep != nil {
		req.Endpoint = &apimanagement.APIInstanceEndpoint{
			DeploymentType: ep.DeploymentType.ValueString(),
			Type:           ep.Type.ValueString(),
		}

		req.Endpoint.TLSContexts = &apimanagement.APIInstanceTLSContexts{}

		proxyURI := buildProxyURI(ep)
		req.Endpoint.ProxyURI = &proxyURI
	}

	if !data.ConsumerEndpoint.IsNull() && !data.ConsumerEndpoint.IsUnknown() {
		ce := data.ConsumerEndpoint.ValueString()
		req.EndpointURI = &ce
	}

	if dep := deploymentFromObject(data.Deployment); dep != nil {
		req.Deployment = &apimanagement.APIInstanceDeployment{
			EnvironmentID:  dep.EnvironmentID.ValueString(),
			Type:           dep.Type.ValueString(),
			ExpectedStatus: dep.ExpectedStatus.ValueString(),
			Overwrite:      dep.Overwrite.ValueBool(),
			TargetID:       dep.TargetID.ValueString(),
			TargetName:     dep.TargetName.ValueString(),
			GatewayVersion: dep.GatewayVersion.ValueString(),
		}
		applyOmniClusterDeployment(req.Deployment, configuredString(data.OmniClusterID))
	}

	if !data.UpstreamURI.IsNull() && !data.UpstreamURI.IsUnknown() {
		req.Routing = []apimanagement.APIInstanceRoute{
			{
				Upstreams: []apimanagement.APIInstanceUpstream{
					{Weight: 100, URI: data.UpstreamURI.ValueString()},
				},
			},
		}
	} else {
		req.Routing = r.expandRouting(ctx, data.Routing)
	}

	return req
}

func (r *APIInstanceResource) expandUpdateRequest(ctx context.Context, data APIInstanceResourceModel) *apimanagement.UpdateAPIInstanceRequest {
	req := &apimanagement.UpdateAPIInstanceRequest{}

	tech := technologyToAPI(data.Technology.ValueString())
	req.Technology = &tech

	if !data.InstanceLabel.IsNull() && !data.InstanceLabel.IsUnknown() {
		il := data.InstanceLabel.ValueString()
		req.InstanceLabel = &il
	}

	if ep := endpointFromObject(data.Endpoint); ep != nil {
		req.Endpoint = &apimanagement.APIInstanceEndpoint{
			DeploymentType: ep.DeploymentType.ValueString(),
			Type:           ep.Type.ValueString(),
		}

		req.Endpoint.TLSContexts = &apimanagement.APIInstanceTLSContexts{}

		proxyURI := buildProxyURI(ep)
		req.Endpoint.ProxyURI = &proxyURI
	}

	if !data.ConsumerEndpoint.IsNull() && !data.ConsumerEndpoint.IsUnknown() {
		ce := data.ConsumerEndpoint.ValueString()
		req.EndpointURI = &ce
	}

	// Asset version can be updated via root-level assetVersion field.
	// AssetID and GroupID are immutable (changes require resource recreation).
	if data.Spec != nil && !data.Spec.Version.IsNull() && !data.Spec.Version.IsUnknown() {
		version := data.Spec.Version.ValueString()
		req.AssetVersion = &version
	}

	if dep := deploymentFromObject(data.Deployment); dep != nil {
		req.Deployment = &apimanagement.APIInstanceDeployment{
			EnvironmentID:  dep.EnvironmentID.ValueString(),
			Type:           dep.Type.ValueString(),
			ExpectedStatus: dep.ExpectedStatus.ValueString(),
			Overwrite:      dep.Overwrite.ValueBool(),
			TargetID:       dep.TargetID.ValueString(),
			TargetName:     dep.TargetName.ValueString(),
			GatewayVersion: dep.GatewayVersion.ValueString(),
		}
		applyOmniClusterDeployment(req.Deployment, configuredString(data.OmniClusterID))
	}

	// Routing is immutable after creation — the PATCH payload carries the current
	// server routing (id+weight refs) unchanged. Only the top-level upstreams change.
	// Routing and Upstreams are populated by the Update function after fetching
	// current state from the API; leave them nil here.
	if !data.UpstreamURI.IsNull() && !data.UpstreamURI.IsUnknown() {
		upstream := apimanagement.APIInstanceUpstream{URI: data.UpstreamURI.ValueString()}
		req.Upstreams = []apimanagement.APIInstanceUpstream{upstream}
	} else {
		req.Upstreams = collectUpstreams(r.expandRouting(ctx, data.Routing))
	}

	return req
}

// collectUpstreams flattens all upstreams across all routes into the top-level
// upstreams array required by the PATCH API. Deduplicates by ID when available.
func collectUpstreams(routes []apimanagement.APIInstanceRoute) []apimanagement.APIInstanceUpstream {
	seen := make(map[string]bool)
	var result []apimanagement.APIInstanceUpstream
	for _, route := range routes {
		for _, us := range route.Upstreams {
			key := us.URI
			if us.ID != "" {
				key = us.ID
			}
			if !seen[key] {
				seen[key] = true
				result = append(result, us)
			}
		}
	}
	return result
}

// buildUpdateRoutingAndCatalog constructs the PATCH routing[] and upstreams[]
// from the plan, resolving server-side upstream IDs by label first, URI second.
//
// The Anypoint PATCH endpoint requires routing[].upstreams[] to be strict
// {id, weight} references — inline {uri, label, tls} entries are rejected.
// Callers MUST register any new upstreams via registerNewUpstreams before
// calling this; otherwise resolveID will fail and the upstream will be skipped.
//
// The top-level upstreams catalog carries every referenced upstream (by id)
// with its current label/uri/tls so field changes propagate in the same PATCH.
func (r *APIInstanceResource) buildUpdateRoutingAndCatalog(
	ctx context.Context,
	plan APIInstanceResourceModel,
	existing []apimanagement.APIUpstream,
) ([]apimanagement.APIInstanceRoute, []apimanagement.APIInstanceUpstream) {
	planRoutes := r.planRoutesForPATCH(ctx, plan)
	if len(planRoutes) == 0 {
		return nil, nil
	}

	resolveID := upstreamIDResolver(existing)

	// Track which existing upstreams currently carry a TLS context, so we can tell
	// a genuine removal (plan drops tls_context_id) apart from "never had one".
	hadTLSByID := make(map[string]bool, len(existing))
	for _, us := range existing {
		if us.ID != "" && us.TLSContext != nil {
			hadTLSByID[us.ID] = true
		}
	}

	routing := make([]apimanagement.APIInstanceRoute, 0, len(planRoutes))
	catalog := make([]apimanagement.APIInstanceUpstream, 0)
	seenCatalog := make(map[string]bool)

	for _, route := range planRoutes {
		newRoute := apimanagement.APIInstanceRoute{
			Label: route.Label,
			Rules: route.Rules,
		}
		for _, us := range route.Upstreams {
			id := resolveID(us)
			if id == "" {
				// Should have been registered already. Skip rather than send an
				// inline entry the API will reject.
				continue
			}
			newRoute.Upstreams = append(newRoute.Upstreams, apimanagement.APIInstanceUpstream{
				ID:     id,
				Weight: us.Weight,
			})
			if !seenCatalog[id] {
				seenCatalog[id] = true
				catalog = append(catalog, apimanagement.APIInstanceUpstream{
					ID:         id,
					Label:      us.Label,
					URI:        us.URI,
					TLSContext: us.TLSContext,
					// The plan removed tls_context_id but the server still has one:
					// force an explicit null so the PATCH actually detaches it.
					ClearTLSContext: us.TLSContext == nil && hadTLSByID[id],
				})
			}
		}
		routing = append(routing, newRoute)
	}

	return routing, catalog
}

// planRoutesForPATCH expands plan.Routing, falling back to the upstream_uri
// shortcut shape when the user used that instead of a full routing block.
func (r *APIInstanceResource) planRoutesForPATCH(ctx context.Context, plan APIInstanceResourceModel) []apimanagement.APIInstanceRoute {
	planRoutes := r.expandRouting(ctx, plan.Routing)
	if len(planRoutes) > 0 {
		return planRoutes
	}
	if !plan.UpstreamURI.IsNull() && !plan.UpstreamURI.IsUnknown() {
		return []apimanagement.APIInstanceRoute{{
			Upstreams: []apimanagement.APIInstanceUpstream{
				{Weight: 100, URI: plan.UpstreamURI.ValueString()},
			},
		}}
	}
	return nil
}

// upstreamIDResolver returns a function that maps a plan upstream to its
// server-assigned id by label (preferred) or URI (fallback).
func upstreamIDResolver(existing []apimanagement.APIUpstream) func(apimanagement.APIInstanceUpstream) string {
	idByLabel := make(map[string]string, len(existing))
	idByURI := make(map[string]string, len(existing))
	for _, us := range existing {
		if us.ID == "" {
			continue
		}
		if us.Label != "" {
			idByLabel[us.Label] = us.ID
		}
		if us.URI != "" {
			idByURI[us.URI] = us.ID
		}
	}
	return func(us apimanagement.APIInstanceUpstream) string {
		if us.Label != "" {
			if id, ok := idByLabel[us.Label]; ok {
				return id
			}
		}
		if us.URI != "" {
			if id, ok := idByURI[us.URI]; ok {
				return id
			}
		}
		return ""
	}
}

// registerNewUpstreams handles the first leg of the two-step PATCH dance:
// any plan upstream with no matching server upstream (by label or URI) is
// added to the top-level catalog while the server's current routing is left
// untouched. The server assigns ids, which the caller picks up via a fresh
// ListUpstreams. Returns nil if there is nothing to register.
func (r *APIInstanceResource) registerNewUpstreams(ctx context.Context, plan APIInstanceResourceModel, orgID, envID string, apiID int) error {
	planRoutes := r.planRoutesForPATCH(ctx, plan)
	if len(planRoutes) == 0 {
		return nil
	}

	existing, err := r.client.ListUpstreams(ctx, orgID, envID, apiID)
	if err != nil {
		// If we can't list, the main PATCH will surface a better error.
		return nil
	}
	resolveID := upstreamIDResolver(existing)

	// Start the new catalog from the existing upstreams (preserved as-is by id),
	// then append any plan upstream that doesn't resolve.
	newCatalog := make([]apimanagement.APIInstanceUpstream, 0, len(existing))
	for _, us := range existing {
		newCatalog = append(newCatalog, apimanagement.APIInstanceUpstream{ID: us.ID})
	}

	seen := make(map[string]bool)
	added := 0
	for _, route := range planRoutes {
		for _, us := range route.Upstreams {
			if resolveID(us) != "" {
				continue
			}
			// Dedup by (label,uri) so two routes referencing the same new
			// upstream only register it once.
			key := us.Label + "|" + us.URI
			if seen[key] {
				continue
			}
			seen[key] = true
			newCatalog = append(newCatalog, apimanagement.APIInstanceUpstream{
				Label:      us.Label,
				URI:        us.URI,
				TLSContext: us.TLSContext,
			})
			added++
		}
	}
	if added == 0 {
		return nil
	}

	current, err := r.client.GetAPIInstance(ctx, orgID, envID, apiID)
	if err != nil {
		return fmt.Errorf("fetch current instance: %w", err)
	}

	// Routing is sent unchanged (id+weight refs) so the server only validates
	// the catalog change. The new entries land with server-assigned ids.
	preReq := &apimanagement.UpdateAPIInstanceRequest{
		Routing:   current.Routing,
		Upstreams: newCatalog,
	}
	if _, err := r.client.UpdateAPIInstance(ctx, orgID, envID, apiID, preReq); err != nil {
		return fmt.Errorf("register new upstreams: %w", err)
	}
	return nil
}

// stampUpstreamIDs fills in server-assigned IDs on the top-level upstreams list
// by matching on URI. Upstreams with no match (new upstreams) are left without an ID —
// the API assigns one when it creates them.
func (r *APIInstanceResource) stampUpstreamIDs(existing []apimanagement.APIUpstream, upstreams []apimanagement.APIInstanceUpstream) {
	byURI := make(map[string]string, len(existing))
	for _, us := range existing {
		if us.ID != "" && us.URI != "" {
			byURI[us.URI] = us.ID
		}
	}
	for i := range upstreams {
		if id, ok := byURI[upstreams[i].URI]; ok {
			upstreams[i].ID = id
		}
	}
}

func (r *APIInstanceResource) expandRouting(ctx context.Context, routingList types.List) []apimanagement.APIInstanceRoute {
	if routingList.IsNull() || routingList.IsUnknown() {
		return nil
	}

	var routes []RouteModel
	routingList.ElementsAs(ctx, &routes, false)

	apiRoutes := make([]apimanagement.APIInstanceRoute, 0, len(routes))
	for _, route := range routes {
		apiRoute := apimanagement.APIInstanceRoute{
			Label: route.Label.ValueString(),
		}

		if route.Rules != nil {
			rules := &apimanagement.APIInstanceRules{}
			if !route.Rules.Methods.IsNull() && !route.Rules.Methods.IsUnknown() {
				rules.Methods = route.Rules.Methods.ValueString()
			}
			if !route.Rules.Path.IsNull() && !route.Rules.Path.IsUnknown() {
				rules.Path = route.Rules.Path.ValueString()
			}
			if !route.Rules.Host.IsNull() && !route.Rules.Host.IsUnknown() {
				rules.Host = route.Rules.Host.ValueString()
			}
			if !route.Rules.Headers.IsNull() && !route.Rules.Headers.IsUnknown() {
				hdrs := make(map[string]string)
				route.Rules.Headers.ElementsAs(ctx, &hdrs, false)
				rules.Headers = hdrs
			}
			apiRoute.Rules = rules
		}

		var upstreams []UpstreamModel
		route.Upstreams.ElementsAs(ctx, &upstreams, false)

		for _, us := range upstreams {
			upstream := apimanagement.APIInstanceUpstream{
				Weight: int(us.Weight.ValueInt64()),
				URI:    us.URI.ValueString(),
				Label:  us.Label.ValueString(),
			}
			if !us.TLSContextID.IsNull() && !us.TLSContextID.IsUnknown() {
				parts := strings.Split(us.TLSContextID.ValueString(), "/")
				if len(parts) == 2 {
					upstream.TLSContext = &apimanagement.APIInstanceUpstreamTLS{
						SecretGroupID: parts[0],
						TLSContextID:  parts[1],
					}
				}
			}
			apiRoute.Upstreams = append(apiRoute.Upstreams, upstream)
		}

		apiRoutes = append(apiRoutes, apiRoute)
	}

	return apiRoutes
}

// enrichInstanceRouting resolves upstream IDs in instance.Routing to their
// label and URI by calling the dedicated upstreams endpoint. Used on the
// import path where the GET /apis/{id} response only carries upstream IDs.
func (r *APIInstanceResource) enrichInstanceRouting(ctx context.Context, inst *apimanagement.APIInstance, orgID, envID string, apiID int) {
	upstreams, err := r.client.ListUpstreams(ctx, orgID, envID, apiID)
	if err != nil {
		tflog.Warn(ctx, "failed to fetch upstreams for enrichment; routing URIs will be empty", map[string]interface{}{
			"api_id": apiID,
			"error":  err.Error(),
		})
		return
	}

	byID := make(map[string]apimanagement.APIUpstream, len(upstreams))
	for _, us := range upstreams {
		byID[us.ID] = us
	}

	for i, route := range inst.Routing {
		for j, routeUpstream := range route.Upstreams {
			if named, ok := byID[routeUpstream.ID]; ok {
				inst.Routing[i].Upstreams[j].URI = named.URI
				inst.Routing[i].Upstreams[j].Label = named.Label
				if named.TLSContext != nil {
					inst.Routing[i].Upstreams[j].TLSContext = named.TLSContext
				}
			}
		}
	}
}

func (r *APIInstanceResource) flattenInstance(_ context.Context, inst *apimanagement.APIInstance, data *APIInstanceResourceModel, orgID, envID string) {
	data.ID = types.StringValue(strconv.Itoa(inst.ID))
	data.Status = types.StringValue(inst.Status)
	data.AssetID = types.StringValue(inst.AssetID)
	data.AssetVersion = types.StringValue(inst.AssetVersion)
	data.ProductVersion = types.StringValue(inst.ProductVersion)
	data.Technology = types.StringValue(technologyFromAPI(inst.Technology))

	if data.OrganizationID.IsNull() || data.OrganizationID.IsUnknown() || data.OrganizationID.ValueString() == "" {
		data.OrganizationID = types.StringValue(orgID)
	}
	data.EnvironmentID = types.StringValue(envID)

	if inst.ProviderID != nil {
		data.ProviderID = types.StringValue(*inst.ProviderID)
	}
	if inst.InstanceLabel != "" {
		data.InstanceLabel = types.StringValue(inst.InstanceLabel)
	}
	if inst.ApprovalMethod != "" {
		data.ApprovalMethod = types.StringValue(inst.ApprovalMethod)
	}

	if inst.Spec != nil {
		data.Spec = &SpecModel{
			AssetID: types.StringValue(inst.Spec.AssetID),
			GroupID: types.StringValue(inst.Spec.GroupID),
			Version: types.StringValue(inst.Spec.Version),
		}
	} else if inst.AssetID != "" {
		data.Spec = &SpecModel{
			AssetID: types.StringValue(inst.AssetID),
			GroupID: types.StringValue(orgID),
			Version: types.StringValue(inst.AssetVersion),
		}
	}

	if inst.Endpoint != nil {
		ep := &EndpointModel{
			DeploymentType: types.StringValue(inst.Endpoint.DeploymentType),
			Type:           types.StringValue(inst.Endpoint.Type),
		}

		if inst.Endpoint.ProxyURI != nil && *inst.Endpoint.ProxyURI != "" {
			basePath, port := parseProxyURI(*inst.Endpoint.ProxyURI)
			ep.BasePath = types.StringValue(basePath)
			ep.Port = types.Int64Value(port)
		} else {
			ep.BasePath = types.StringNull()
			ep.Port = types.Int64Value(defaultProxyPort)
		}

		if inst.Endpoint.ResponseTimeout != nil {
			ep.ResponseTimeout = types.Int64Value(int64(*inst.Endpoint.ResponseTimeout))
		} else {
			ep.ResponseTimeout = types.Int64Null()
		}

		data.Endpoint = endpointToObject(ep)
	} else {
		data.Endpoint = types.ObjectNull(endpointAttrTypes)
	}

	if inst.EndpointURI != "" {
		data.ConsumerEndpoint = types.StringValue(inst.EndpointURI)
	} else {
		data.ConsumerEndpoint = types.StringNull()
	}

	if inst.Deployment != nil {
		data.Deployment = deploymentToObject(&DeploymentModel{
			EnvironmentID:  types.StringValue(inst.Deployment.EnvironmentID),
			Type:           types.StringValue(inst.Deployment.Type),
			ExpectedStatus: types.StringValue(inst.Deployment.ExpectedStatus),
			Overwrite:      types.BoolValue(inst.Deployment.Overwrite),
			TargetID:       types.StringValue(inst.Deployment.TargetID),
			TargetName:     types.StringValue(inst.Deployment.TargetName),
			GatewayVersion: types.StringValue(inst.Deployment.GatewayVersion),
		})
		if inst.Deployment.OmniClusterID != "" {
			data.OmniClusterID = types.StringValue(inst.Deployment.OmniClusterID)
		} else {
			data.OmniClusterID = types.StringNull()
		}
	} else {
		data.Deployment = types.ObjectNull(deploymentAttrTypes)
		data.OmniClusterID = types.StringNull()
	}

	// Flatten routing into types.List
	rulesObjType := types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"methods": types.StringType,
			"path":    types.StringType,
			"host":    types.StringType,
			"headers": types.MapType{ElemType: types.StringType},
		},
	}
	upstreamObjType := types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"weight":         types.Int64Type,
			"uri":            types.StringType,
			"label":          types.StringType,
			"tls_context_id": types.StringType,
		},
	}
	routeObjType := types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"label":     types.StringType,
			"rules":     rulesObjType,
			"upstreams": types.ListType{ElemType: upstreamObjType},
		},
	}

	if len(inst.Routing) > 0 {
		routeElems := make([]attr.Value, 0, len(inst.Routing))
		for _, route := range inst.Routing {
			usElems := make([]attr.Value, 0, len(route.Upstreams))
			for _, us := range route.Upstreams {
				var tlsCtxVal attr.Value
				if us.TLSContext != nil && us.TLSContext.SecretGroupID != "" && us.TLSContext.TLSContextID != "" {
					tlsCtxVal = types.StringValue(fmt.Sprintf("%s/%s", us.TLSContext.SecretGroupID, us.TLSContext.TLSContextID))
				} else {
					tlsCtxVal = types.StringNull()
				}
				usObj, usDiags := types.ObjectValue(
					upstreamObjType.AttrTypes,
					map[string]attr.Value{
						"weight": types.Int64Value(int64(us.Weight)),
						"uri": func() attr.Value {
							if us.URI == "" {
								return types.StringNull()
							}
							return types.StringValue(us.URI)
						}(),
						"label": func() attr.Value {
							if us.Label == "" {
								return types.StringNull()
							}
							return types.StringValue(us.Label)
						}(),
						"tls_context_id": tlsCtxVal,
					},
				)
				if usDiags.HasError() {
					continue
				}
				usElems = append(usElems, usObj)
			}

			var rulesVal attr.Value
			if route.Rules != nil {
				methods := types.StringNull()
				if route.Rules.Methods != "" {
					methods = types.StringValue(route.Rules.Methods)
				}
				pathVal := types.StringNull()
				if route.Rules.Path != "" {
					pathVal = types.StringValue(route.Rules.Path)
				}
				hostVal := types.StringNull()
				if route.Rules.Host != "" {
					hostVal = types.StringValue(route.Rules.Host)
				}
				var headersVal attr.Value
				if len(route.Rules.Headers) > 0 {
					hdrElems := make(map[string]attr.Value, len(route.Rules.Headers))
					for k, v := range route.Rules.Headers {
						hdrElems[k] = types.StringValue(v)
					}
					headersVal = types.MapValueMust(types.StringType, hdrElems)
				} else {
					headersVal = types.MapNull(types.StringType)
				}
				rulesObj, rulesDiags := types.ObjectValue(
					rulesObjType.AttrTypes,
					map[string]attr.Value{
						"methods": methods,
						"path":    pathVal,
						"host":    hostVal,
						"headers": headersVal,
					},
				)
				if rulesDiags.HasError() {
					rulesVal = types.ObjectNull(rulesObjType.AttrTypes)
				} else {
					rulesVal = rulesObj
				}
			} else {
				rulesVal = types.ObjectNull(rulesObjType.AttrTypes)
			}

			routeObj, routeDiags := types.ObjectValue(
				routeObjType.AttrTypes,
				map[string]attr.Value{
					"label":     types.StringValue(route.Label),
					"rules":     rulesVal,
					"upstreams": types.ListValueMust(upstreamObjType, usElems),
				},
			)
			if !routeDiags.HasError() {
				routeElems = append(routeElems, routeObj)
			}
		}

		data.Routing = types.ListValueMust(routeObjType, routeElems)
	} else {
		data.Routing = types.ListNull(routeObjType)
	}
}
