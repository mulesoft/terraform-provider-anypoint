package apimanagement

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/mulesoft/terraform-provider-anypoint/internal/client"
)

// omniGatewayClusterPageSize is the Gateway Manager maximum of 100.
// Tests lower it to prove the client follows totalElements across pages.
var omniGatewayClusterPageSize = 100

// OmniGatewayClusterClient calls the Gateway Manager cluster API.
// A cluster is the V2 replacement for one sized managed gateway. Shards are
// created by API Manager when an API is deployed, not by this client.
type OmniGatewayClusterClient struct {
	*client.AnypointClient
}

// NewOmniGatewayClusterClient creates a client from the shared provider config.
func NewOmniGatewayClusterClient(config *client.Config) (*OmniGatewayClusterClient, error) {
	anypointClient, err := client.NewAnypointClient(config)
	if err != nil {
		return nil, err
	}
	return &OmniGatewayClusterClient{AnypointClient: anypointClient}, nil
}

// ClusterIngress is the cluster TLS switches. The public hostname is not here.
type ClusterIngress struct {
	LastMileSecurity  bool `json:"lastMileSecurity"`
	ForwardSSLSession bool `json:"forwardSslSession"`
}

// ClusterEgress exposes the in-cluster port used by APIs consumed as connections.
type ClusterEgress struct {
	Enabled bool `json:"enabled"`
}

// ClusterScaling is required for a Runtime Fabric target and rejected for a
// private space or a shared space.
type ClusterScaling struct {
	MaxShardReplicas int `json:"maxShardReplicas"`
	MaxBGShards      int `json:"maxBGShards"`
}

// ClusterOrganizationSelector is either every child business group or one id.
type ClusterOrganizationSelector struct {
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`
}

// ClusterEnvironmentSelector is a class of environments or an explicit id list.
type ClusterEnvironmentSelector struct {
	Kind string   `json:"kind"`
	IDs  []string `json:"ids,omitempty"`
}

// ClusterSharingRule authorizes business groups and environments to deploy to the cluster.
type ClusterSharingRule struct {
	Organizations ClusterOrganizationSelector `json:"organizations"`
	Environments  ClusterEnvironmentSelector  `json:"environments"`
}

// ClusterSharing is the deployment policy. The owner organization and environment are implicit.
type ClusterSharing struct {
	Rules []ClusterSharingRule `json:"rules"`
}

// ClusterAuditDate is one timestamp from the cluster audit block.
type ClusterAuditDate struct {
	Date string `json:"date"`
}

// ClusterAudit holds created and updated timestamps.
type ClusterAudit struct {
	Created ClusterAuditDate `json:"created"`
	Updated ClusterAuditDate `json:"updated"`
}

// OmniGatewayCluster is the Gateway Manager cluster representation.
type OmniGatewayCluster struct {
	ID                   string          `json:"id"`
	Name                 string          `json:"name"`
	Description          string          `json:"description,omitempty"`
	OrganizationID       string          `json:"organizationId,omitempty"`
	EnvironmentID        string          `json:"environmentId,omitempty"`
	TargetID             string          `json:"targetId"`
	TargetName           string          `json:"targetName,omitempty"`
	TargetType           string          `json:"targetType,omitempty"`
	Region               string          `json:"region,omitempty"`
	ReleaseChannel       string          `json:"releaseChannel"`
	RuntimeVersion       string          `json:"runtimeVersion"`
	Ingress              ClusterIngress  `json:"ingress"`
	Egress               ClusterEgress   `json:"egress"`
	RuntimeConfiguration json.RawMessage `json:"runtimeConfiguration"`
	Sharing              ClusterSharing  `json:"sharing"`
	Scaling              *ClusterScaling `json:"scaling,omitempty"`
	Status               string          `json:"status,omitempty"`
	Audit                ClusterAudit    `json:"audit"`
}

// CreateOmniGatewayClusterRequest is the POST body. Name and targetId are immutable.
type CreateOmniGatewayClusterRequest struct {
	Name                 string          `json:"name"`
	TargetID             string          `json:"targetId"`
	Description          string          `json:"description,omitempty"`
	ReleaseChannel       string          `json:"releaseChannel"`
	RuntimeVersion       string          `json:"runtimeVersion"`
	Ingress              ClusterIngress  `json:"ingress"`
	Egress               ClusterEgress   `json:"egress"`
	RuntimeConfiguration json.RawMessage `json:"runtimeConfiguration"`
	Sharing              ClusterSharing  `json:"sharing"`
	Scaling              *ClusterScaling `json:"scaling,omitempty"`
}

// UpdateOmniGatewayClusterRequest is the PUT body. Name and targetId are not accepted.
type UpdateOmniGatewayClusterRequest struct {
	Description          string          `json:"description,omitempty"`
	ReleaseChannel       string          `json:"releaseChannel"`
	RuntimeVersion       string          `json:"runtimeVersion"`
	Ingress              ClusterIngress  `json:"ingress"`
	Egress               ClusterEgress   `json:"egress"`
	RuntimeConfiguration json.RawMessage `json:"runtimeConfiguration"`
	Sharing              ClusterSharing  `json:"sharing"`
	Scaling              *ClusterScaling `json:"scaling,omitempty"`
}

type omniGatewayClusterList struct {
	Content       []OmniGatewayCluster `json:"content"`
	TotalElements int                  `json:"totalElements"`
	PageNumber    int                  `json:"pageNumber"`
	PageSize      int                  `json:"pageSize"`
}

func (c *OmniGatewayClusterClient) clustersURL(orgID, envID string) string {
	return fmt.Sprintf("%s/gatewaymanager/api/v1/organizations/%s/environments/%s/clusters", c.BaseURL, orgID, envID)
}

// CreateOmniGatewayCluster creates a cluster. It does not allocate shards.
func (c *OmniGatewayClusterClient) CreateOmniGatewayCluster(ctx context.Context, orgID, envID string, request *CreateOmniGatewayClusterRequest) (*OmniGatewayCluster, error) {
	endpoint := c.clustersURL(orgID, envID)
	body, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal cluster request: %w", err)
	}
	resp, err := c.do(ctx, http.MethodPost, endpoint, orgID, envID, body)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated {
		return nil, c.readError("create", endpoint, resp)
	}
	return decodeCluster(resp.Body)
}

// GetOmniGatewayCluster retrieves one cluster. A missing cluster returns a not-found error.
func (c *OmniGatewayClusterClient) GetOmniGatewayCluster(ctx context.Context, orgID, envID, clusterID string) (*OmniGatewayCluster, error) {
	endpoint := c.clustersURL(orgID, envID) + "/" + url.PathEscape(clusterID)
	resp, err := c.do(ctx, http.MethodGet, endpoint, orgID, envID, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, c.readError("read", endpoint, resp)
	}
	return decodeCluster(resp.Body)
}

// ListOmniGatewayClusters returns every cluster owned by or shared with the environment.
func (c *OmniGatewayClusterClient) ListOmniGatewayClusters(ctx context.Context, orgID, envID string) ([]OmniGatewayCluster, error) {
	var all []OmniGatewayCluster
	for page := 0; page < 1000; page++ {
		endpoint := c.clustersURL(orgID, envID)
		q := url.Values{}
		q.Set("pageNumber", strconv.Itoa(page))
		q.Set("pageSize", strconv.Itoa(omniGatewayClusterPageSize))
		endpoint += "?" + q.Encode()

		resp, err := c.do(ctx, http.MethodGet, endpoint, orgID, envID, nil)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			err := c.readError("list", endpoint, resp)
			_ = resp.Body.Close()
			return nil, err
		}
		var pageBody omniGatewayClusterList
		err = json.NewDecoder(resp.Body).Decode(&pageBody)
		_ = resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("failed to decode cluster list: %w", err)
		}
		all = append(all, pageBody.Content...)
		if len(pageBody.Content) == 0 || len(pageBody.Content) < omniGatewayClusterPageSize {
			break
		}
		if pageBody.TotalElements > 0 && len(all) >= pageBody.TotalElements {
			break
		}
	}
	return all, nil
}

// UpdateOmniGatewayCluster replaces the mutable cluster configuration.
func (c *OmniGatewayClusterClient) UpdateOmniGatewayCluster(ctx context.Context, orgID, envID, clusterID string, request *UpdateOmniGatewayClusterRequest) (*OmniGatewayCluster, error) {
	endpoint := c.clustersURL(orgID, envID) + "/" + url.PathEscape(clusterID)
	body, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal cluster update: %w", err)
	}
	resp, err := c.do(ctx, http.MethodPut, endpoint, orgID, envID, body)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, c.readError("update", endpoint, resp)
	}
	return decodeCluster(resp.Body)
}

// DeleteOmniGatewayCluster deletes a cluster.
func (c *OmniGatewayClusterClient) DeleteOmniGatewayCluster(ctx context.Context, orgID, envID, clusterID string) error {
	endpoint := c.clustersURL(orgID, envID) + "/" + url.PathEscape(clusterID)
	resp, err := c.do(ctx, http.MethodDelete, endpoint, orgID, envID, nil)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return c.readError("delete", endpoint, resp)
	}
	return nil
}

func (c *OmniGatewayClusterClient) do(ctx context.Context, method, endpoint, orgID, envID string, body []byte) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("X-ANYPNT-ORG-ID", orgID)
	req.Header.Set("X-ANYPNT-ENV-ID", envID)
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	return resp, nil
}

func (c *OmniGatewayClusterClient) readError(action, endpoint string, resp *http.Response) error {
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusNotFound {
		return client.NewNotFoundError("managed omni gateway cluster")
	}
	if authErr := client.AuthContextErrorIfUnauthorized(resp.StatusCode, endpoint, string(body)); authErr != nil {
		return authErr
	}
	return fmt.Errorf("failed to %s managed omni gateway cluster with status %d: %s", action, resp.StatusCode, string(body))
}

func decodeCluster(body io.Reader) (*OmniGatewayCluster, error) {
	var cluster OmniGatewayCluster
	if err := json.NewDecoder(body).Decode(&cluster); err != nil {
		return nil, fmt.Errorf("failed to decode cluster response: %w", err)
	}
	return &cluster, nil
}
