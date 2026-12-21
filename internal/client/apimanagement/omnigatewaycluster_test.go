package apimanagement

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mulesoft/terraform-provider-anypoint/internal/client"
)

func newClusterTestClient(t *testing.T, handler http.Handler) *OmniGatewayClusterClient {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return &OmniGatewayClusterClient{AnypointClient: &client.AnypointClient{
		BaseURL:    srv.URL,
		Token:      "token",
		HTTPClient: srv.Client(),
	}}
}

func TestOmniGatewayClusterClient_CreateOmitsScalingAndImmutableUpdateFields(t *testing.T) {
	var created, updated map[string]any
	c := newClusterTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/gatewaymanager/api/v1/organizations/org/environments/env/clusters":
			if err := json.Unmarshal(body, &created); err != nil {
				t.Errorf("create body: %v", err)
			}
			if r.Header.Get("Authorization") != "Bearer token" {
				t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write(clusterJSON(t, "cluster-1"))
		case r.Method == http.MethodPut && r.URL.Path == "/gatewaymanager/api/v1/organizations/org/environments/env/clusters/cluster-1":
			if err := json.Unmarshal(body, &updated); err != nil {
				t.Errorf("update body: %v", err)
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(clusterJSON(t, "cluster-1"))
		default:
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusInternalServerError)
		}
	}))

	createdCluster, err := c.CreateOmniGatewayCluster(context.Background(), "org", "env", &CreateOmniGatewayClusterRequest{
		Name:                 "orders-cluster",
		TargetID:             "cloudhub-us-east-2",
		ReleaseChannel:       "lts",
		RuntimeVersion:       "1.15.0",
		Ingress:              ClusterIngress{LastMileSecurity: true, ForwardSSLSession: false},
		Egress:               ClusterEgress{Enabled: false},
		RuntimeConfiguration: json.RawMessage(`{"timeouts":{"upstreamResponseSeconds":15}}`),
		Sharing: ClusterSharing{Rules: []ClusterSharingRule{{
			Organizations: ClusterOrganizationSelector{Kind: "allChildren"},
			Environments:  ClusterEnvironmentSelector{Kind: "all"},
		}}},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if createdCluster.ID != "cluster-1" {
		t.Fatalf("id = %q", createdCluster.ID)
	}
	if _, ok := created["scaling"]; ok {
		t.Errorf("create body included scaling: %v", created["scaling"])
	}
	orgs := created["sharing"].(map[string]any)["rules"].([]any)[0].(map[string]any)["organizations"].(map[string]any)
	if _, ok := orgs["id"]; ok {
		t.Errorf("allChildren selector included id: %v", orgs)
	}

	if _, err := c.UpdateOmniGatewayCluster(context.Background(), "org", "env", "cluster-1", &UpdateOmniGatewayClusterRequest{
		ReleaseChannel:       "edge",
		RuntimeVersion:       "1.16.0",
		Ingress:              ClusterIngress{LastMileSecurity: true, ForwardSSLSession: true},
		Egress:               ClusterEgress{Enabled: true},
		RuntimeConfiguration: json.RawMessage(`{}`),
		Sharing:              ClusterSharing{Rules: []ClusterSharingRule{}},
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if _, ok := updated["name"]; ok {
		t.Errorf("update body included name")
	}
	if _, ok := updated["targetId"]; ok {
		t.Errorf("update body included targetId")
	}
	if updated["releaseChannel"] != "edge" {
		t.Errorf("releaseChannel = %v", updated["releaseChannel"])
	}
}

func TestOmniGatewayClusterClient_GetNotFoundAndListPages(t *testing.T) {
	c := newClusterTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gatewaymanager/api/v1/organizations/org/environments/env/clusters/missing":
			http.NotFound(w, r)
		case "/gatewaymanager/api/v1/organizations/org/environments/env/clusters":
			page := r.URL.Query().Get("pageNumber")
			w.Header().Set("Content-Type", "application/json")
			if page == "0" {
				_, _ = w.Write([]byte(`{"content":[{"id":"a","name":"aaa","targetId":"t","releaseChannel":"lts","runtimeVersion":"1.15.0","ingress":{"lastMileSecurity":true,"forwardSslSession":true},"egress":{"enabled":false},"runtimeConfiguration":{},"sharing":{"rules":[]},"status":"RUNNING","audit":{"created":{"date":"2026-12-18T00:00:00Z"},"updated":{"date":"2026-12-18T00:00:00Z"}}}],"totalElements":2,"pageNumber":0,"pageSize":1}`))
				return
			}
			_, _ = w.Write([]byte(`{"content":[{"id":"b","name":"bbb","targetId":"t","releaseChannel":"lts","runtimeVersion":"1.15.0","ingress":{"lastMileSecurity":true,"forwardSslSession":true},"egress":{"enabled":false},"runtimeConfiguration":{},"sharing":{"rules":[]},"status":"RUNNING","audit":{"created":{"date":"2026-12-18T00:00:00Z"},"updated":{"date":"2026-12-18T00:00:00Z"}}}],"totalElements":2,"pageNumber":1,"pageSize":1}`))
		default:
			http.NotFound(w, r)
		}
	}))

	_, err := c.GetOmniGatewayCluster(context.Background(), "org", "env", "missing")
	if !client.IsNotFound(err) {
		t.Fatalf("Get missing: %v", err)
	}

	previous := omniGatewayClusterPageSize
	omniGatewayClusterPageSize = 1
	t.Cleanup(func() { omniGatewayClusterPageSize = previous })

	listed, err := c.ListOmniGatewayClusters(context.Background(), "org", "env")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(listed) != 2 || listed[0].ID != "a" || listed[1].ID != "b" {
		t.Fatalf("listed = %+v", listed)
	}
}

func TestOmniGatewayClusterClient_Delete(t *testing.T) {
	deleted := false
	c := newClusterTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			deleted = true
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.NotFound(w, r)
	}))
	if err := c.DeleteOmniGatewayCluster(context.Background(), "org", "env", "cluster-1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if !deleted {
		t.Fatal("delete was not called")
	}
}

func clusterJSON(t *testing.T, id string) []byte {
	t.Helper()
	raw, err := json.Marshal(OmniGatewayCluster{
		ID:                   id,
		Name:                 "orders-cluster",
		TargetID:             "cloudhub-us-east-2",
		TargetType:           "shared-space",
		ReleaseChannel:       "lts",
		RuntimeVersion:       "1.15.0",
		Ingress:              ClusterIngress{LastMileSecurity: true, ForwardSSLSession: false},
		Egress:               ClusterEgress{Enabled: false},
		RuntimeConfiguration: json.RawMessage(`{"timeouts":{"upstreamResponseSeconds":15}}`),
		Sharing:              ClusterSharing{Rules: []ClusterSharingRule{}},
		Status:               "RUNNING",
		Audit: ClusterAudit{
			Created: ClusterAuditDate{Date: "2026-12-18T00:00:00Z"},
			Updated: ClusterAuditDate{Date: "2026-12-18T00:00:00Z"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
