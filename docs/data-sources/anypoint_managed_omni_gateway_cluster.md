---
page_title: "anypoint_managed_omni_gateway_cluster Data Source - terraform-provider-anypoint"
subcategory: "API Management"
description: |-
  Reads one Dynamic Omni Gateway cluster.
---

# anypoint_managed_omni_gateway_cluster (Data Source)

Reads one Dynamic Omni Gateway cluster by ID. The cluster may be owned by the environment or shared with it.

```terraform
data "anypoint_managed_omni_gateway_cluster" "orders" {
  id             = "cluster-uuid"
  environment_id = var.environment_id
}

output "cluster_status" {
  value = data.anypoint_managed_omni_gateway_cluster.orders.status
}
```

## Schema

### Required

- `id` (String) Cluster UUID.
- `environment_id` (String) Environment that owns the cluster, or an environment the cluster is shared with.

### Optional

- `organization_id` (String) Organization to read from. Defaults to the provider organization.

### Read-Only

- `name` (String) Cluster name.
- `description` (String) Cluster description.
- `target_id` (String) Private space UUID, Runtime Fabric id, or shared-space slug.
- `target_name` (String) Display name of the target.
- `target_type` (String) `private-space`, `shared-space`, or `runtime-fabric`.
- `region` (String) Region reported for the target.
- `release_channel` (String) Release channel.
- `runtime_version` (String) Gateway runtime version.
- `runtime_configuration` (String) Runtime configuration JSON object.
- `status` (String) Cluster status.
- `created_at` (String) Creation time.
- `updated_at` (String) Last update time.
- `last_mile_security` (Boolean) TLS from the gateway to the upstream.
- `forward_ssl_session` (Boolean) Forward the client TLS session.
- `egress_enabled` (Boolean) Whether the in-cluster egress port is exposed.
- `max_shard_replicas` (Number) Runtime Fabric replica cap. Empty when the target is not Runtime Fabric.
- `max_bg_shards` (Number) Runtime Fabric shard cap per business group. Empty when the target is not Runtime Fabric.
