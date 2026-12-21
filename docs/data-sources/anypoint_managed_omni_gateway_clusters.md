---
page_title: "anypoint_managed_omni_gateway_clusters Data Source - terraform-provider-anypoint"
subcategory: "API Management"
description: |-
  Lists Dynamic Omni Gateway clusters in an environment.
---

# anypoint_managed_omni_gateway_clusters (Data Source)

Lists Dynamic Omni Gateway clusters owned by or shared with an environment.

```terraform
data "anypoint_managed_omni_gateway_clusters" "all" {
  environment_id = var.environment_id
}

output "cluster_names" {
  value = [for cluster in data.anypoint_managed_omni_gateway_clusters.all.clusters : cluster.name]
}
```

## Schema

### Required

- `environment_id` (String) Environment to list from.

### Optional

- `organization_id` (String) Organization to list from. Defaults to the provider organization.

### Read-Only

- `id` (String) `organization_id/environment_id`.
- `clusters` (Attributes List) Matching clusters.

### Nested Schema for `clusters`

Read-Only:

- `id` (String) Cluster UUID.
- `name` (String) Cluster name.
- `description` (String) Cluster description.
- `status` (String) Cluster status.
- `target_id` (String) Private space UUID, Runtime Fabric id, or shared-space slug.
- `target_type` (String) `private-space`, `shared-space`, or `runtime-fabric`.
- `runtime_version` (String) Gateway runtime version.
- `release_channel` (String) Release channel.
