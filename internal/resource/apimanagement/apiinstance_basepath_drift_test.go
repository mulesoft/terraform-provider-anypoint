package apimanagement

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// TestReconcileEndpoint_SurfacesBasePathDrift pins the fix for W-25412584:
// when base_path is changed on Anypoint Platform, Read must surface it as drift
// instead of silently restoring the stored endpoint, which made `terraform plan`
// report "No changes".
func TestReconcileEndpoint_SurfacesBasePathDrift(t *testing.T) {
	str := types.StringValue
	knownPort := types.Int64Value(8081)

	tests := []struct {
		name         string
		kept         types.Object
		fromAPI      types.Object
		wantBasePath types.String
		wantPort     types.Int64
	}{
		{
			name:         "base_path changed on platform is surfaced",
			kept:         endpointObjWithPort("HY", "http", str("old-path"), knownPort, types.Int64Null()),
			fromAPI:      endpointObjWithPort("HY", "http", str("new-path"), knownPort, types.Int64Null()),
			wantBasePath: str("new-path"),
			wantPort:     knownPort,
		},
		{
			name:         "unchanged base_path keeps stored value",
			kept:         endpointObjWithPort("HY", "http", str("my-api"), knownPort, types.Int64Null()),
			fromAPI:      endpointObjWithPort("HY", "http", str("my-api"), knownPort, types.Int64Null()),
			wantBasePath: str("my-api"),
			wantPort:     knownPort,
		},
		{
			name:         "null stored vs empty API base_path is not drift (root path)",
			kept:         endpointObjWithPort("HY", "http", types.StringNull(), knownPort, types.Int64Null()),
			fromAPI:      endpointObjWithPort("HY", "http", str(""), knownPort, types.Int64Null()),
			wantBasePath: types.StringNull(),
			wantPort:     knownPort,
		},
		{
			name:         "change from a path to the root is surfaced",
			kept:         endpointObjWithPort("HY", "http", str("foo"), knownPort, types.Int64Null()),
			fromAPI:      endpointObjWithPort("HY", "http", str(""), knownPort, types.Int64Null()),
			wantBasePath: str(""),
			wantPort:     knownPort,
		},
		{
			name:         "base_path drift still settles an unknown port from the API",
			kept:         endpointObjWithPort("HY", "http", str("old-path"), types.Int64Unknown(), types.Int64Null()),
			fromAPI:      endpointObjWithPort("HY", "http", str("new-path"), types.Int64Value(8082), types.Int64Null()),
			wantBasePath: str("new-path"),
			wantPort:     types.Int64Value(8082),
		},
		{
			// Regression for the v1.1.2 leading-slash false diff: a config value
			// of "/my-api" is stored verbatim but the API returns it without the
			// leading slash ("my-api"). These are equivalent, so Read must keep
			// the stored "/my-api" rather than overwrite it with the stripped form.
			name:         "leading slash difference is not drift (config /my-api vs API my-api)",
			kept:         endpointObjWithPort("HY", "http", str("/my-api"), knownPort, types.Int64Null()),
			fromAPI:      endpointObjWithPort("HY", "http", str("my-api"), knownPort, types.Int64Null()),
			wantBasePath: str("/my-api"),
			wantPort:     knownPort,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := endpointFromObject(reconcileEndpoint(tt.kept, tt.fromAPI))
			if got == nil {
				t.Fatal("reconciled endpoint is null")
			}
			if !got.BasePath.Equal(tt.wantBasePath) {
				t.Errorf("base_path = %s, want %s", got.BasePath, tt.wantBasePath)
			}
			if !got.Port.Equal(tt.wantPort) {
				t.Errorf("port = %s, want %s", got.Port, tt.wantPort)
			}
		})
	}
}

func TestBasePathEqual(t *testing.T) {
	str := types.StringValue
	tests := []struct {
		name string
		a, b types.String
		want bool
	}{
		{"null and empty are both root", types.StringNull(), str(""), true},
		{"null and null", types.StringNull(), types.StringNull(), true},
		{"unknown and empty are both root", types.StringUnknown(), str(""), true},
		{"same path", str("api/v1"), str("api/v1"), true},
		{"different paths", str("old"), str("new"), false},
		{"path vs root", str("foo"), str(""), false},
		{"root vs path", types.StringNull(), str("foo"), false},
		{"leading slash is cosmetic", str("/my-api"), str("my-api"), true},
		{"both leading slash", str("/my-api"), str("/my-api"), true},
		{"leading slash on nested path", str("/api/v1"), str("api/v1"), true},
		{"leading slash vs different path", str("/foo"), str("bar"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := basePathEqual(tt.a, tt.b); got != tt.want {
				t.Errorf("basePathEqual(%s, %s) = %v, want %v", tt.a, tt.b, got, tt.want)
			}
		})
	}
}
