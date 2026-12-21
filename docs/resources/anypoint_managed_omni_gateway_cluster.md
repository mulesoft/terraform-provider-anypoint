---
page_title: "anypoint_managed_omni_gateway_cluster Resource - terraform-provider-anypoint"
subcategory: "API Management"
description: |-
  Manages a Dynamic Omni Gateway cluster.
---

# anypoint_managed_omni_gateway_cluster (Resource)

Manages a Dynamic Omni Gateway cluster. The platform adds shard gateways only when an API, LLM, or MCP instance is deployed onto the cluster. A cluster with no APIs has no gateways, and its status stays `RUNNING`.

This resource does not replace [`anypoint_managed_omni_gateway`](anypoint_managed_omni_gateway.md). Sized small and large gateways stay on that resource. There is no migration from a sized gateway to a cluster.

The public hostname is not a cluster field. It is chosen on the API instance. Cluster ingress only sets the TLS switches `last_mile_security` and `forward_ssl_session`.

-> **Authentication:** Gateway Manager requires **Manage Servers**, **Read Servers**, and **View Organization**, the same scopes as [`anypoint_managed_omni_gateway`](anypoint_managed_omni_gateway.md).

-> **`scaling` is only for Runtime Fabric.** A private space or a shared space rejects `scaling`. A Runtime Fabric target requires `max_shard_replicas` and `max_bg_shards`.

~> **`name` and `target_id` are immutable.** Changing either replaces the cluster.

## Example Usage

Shared space or private space. Omit `scaling`.

```terraform
resource "anypoint_managed_omni_gateway_cluster" "orders" {
  name            = "orders-cluster"
  environment_id  = var.environment_id
  target_id       = "cloudhub-us-east-2"
  release_channel = "lts"
  runtime_version = "1.15.0"

  ingress = {
    last_mile_security  = true
    forward_ssl_session = true
  }

  egress = {
    enabled = false
  }

  runtime_configuration = jsonencode({
    logging = {
      anypoint = {
        forwardLogs = true
      }
      runtimeLogs = {
        logLevel = "info"
      }
    }
    timeouts = {
      upstreamResponseSeconds       = 15
      upstreamConnectionIdleSeconds = 60
    }
    connectionBufferLimits = {
      global = 10485760
    }
  })

  sharing = {
    rules = [
      {
        organizations = { kind = "allChildren" }
        environments  = { kind = "all" }
      }
    ]
  }
}
```

Runtime Fabric. `scaling` is required.

```terraform
resource "anypoint_managed_omni_gateway_cluster" "fabric" {
  name            = "fabric-cluster"
  environment_id  = var.environment_id
  target_id       = var.runtime_fabric_id
  runtime_version = "1.15.0"

  ingress = {
    last_mile_security  = true
    forward_ssl_session = false
  }

  egress = {
    enabled = true
  }

  scaling = {
    max_shard_replicas = 3
    max_bg_shards      = 2
  }

  runtime_configuration = jsonencode({})

  sharing = {
    rules = []
  }
}
```

`runtime_configuration` is an open JSON object. Newer gateway versions add fields. Log and trace forwarding are honored on gateway 1.15 and later. Keep `connectionBufferLimits.global` for 1.15.

## Schema

### Required

- `name` (String) Cluster name. Immutable. 3–42 characters, starting with a letter, using lowercase letters, digits, and hyphens, and ending with a letter or digit.
- `environment_id` (String) Environment that owns the cluster. Changing it replaces the cluster.
- `target_id` (String) Private space UUID, Runtime Fabric id, or shared-space slug such as `cloudhub-us-east-2`. Immutable.
- `runtime_version` (String) Gateway runtime version used by every shard, for example `1.15.0`.
- `ingress` (Attributes) TLS switches. See [below](#nestedatt--ingress).
- `egress` (Attributes) In-cluster connectivity. See [below](#nestedatt--egress).
- `runtime_configuration` (String) Runtime configuration JSON object. Use `jsonencode`.
- `sharing` (Attributes) Who can deploy onto the cluster. See [below](#nestedatt--sharing).

### Optional

- `organization_id` (String) Owning organization. Defaults to the provider organization. Changing a configured value replaces the cluster.
- `description` (String) Up to 500 characters.
- `release_channel` (String) `lts`, `edge`, or `dev`. Defaults to `lts`.
- `scaling` (Attributes) Runtime Fabric capacity. Omit it for a private space or a shared space. See [below](#nestedatt--scaling).

### Read-Only

- `id` (String) Cluster UUID.
- `status` (String) Cluster status. `RUNNING` does not mean a shard exists.
- `target_name` (String) Display name of the target.
- `target_type` (String) `private-space`, `shared-space`, or `runtime-fabric`.
- `region` (String) Region reported for the target.
- `created_at` (String) Creation time.
- `updated_at` (String) Last update time.

<a id="nestedatt--ingress"></a>
### Nested Schema for `ingress`

Required:

- `last_mile_security` (Boolean) TLS from the gateway to the upstream.
- `forward_ssl_session` (Boolean) Forward the client TLS session.

<a id="nestedatt--egress"></a>
### Nested Schema for `egress`

Required:

- `enabled` (Boolean) Exposes the in-cluster port used by APIs consumed as connections.

<a id="nestedatt--sharing"></a>
### Nested Schema for `sharing`

Required:

- `rules` (Attributes List) Sharing rules. An empty list leaves the cluster available only to its owner.

### Nested Schema for `sharing.rules`

Required:

- `organizations` (Attributes)
- `environments` (Attributes)

### Nested Schema for `sharing.rules.organizations`

Required:

- `kind` (String) `allChildren` or `id`.

Optional:

- `id` (String) Business group id. Required when `kind` is `id`. Omit it when `kind` is `allChildren`.

### Nested Schema for `sharing.rules.environments`

Required:

- `kind` (String) `all`, `production`, `sandbox`, or `ids`.

Optional:

- `ids` (List of String) Environment ids. Required when `kind` is `ids`. Omit them otherwise.

<a id="nestedatt--scaling"></a>
### Nested Schema for `scaling`

Required when the block is set:

- `max_shard_replicas` (Number) Maximum replicas of every shard. At least 1.
- `max_bg_shards` (Number) Maximum shards for one business group. At least 1.

## Import

Use the 2-part id for the provider organization and the 3-part id when the cluster belongs to a business group.

```terraform
import {
  to = anypoint_managed_omni_gateway_cluster.imported
  id = "<environment_id>/<cluster_id>"
}

resource "anypoint_managed_omni_gateway_cluster" "imported" {
  name            = "<cluster_name>"
  environment_id  = "<environment_id>"
  target_id       = "<target_id>"
  runtime_version = "<runtime_version>"

  ingress = {
    last_mile_security  = false
    forward_ssl_session = false
  }

  egress = {
    enabled = false
  }

  runtime_configuration = jsonencode({})

  sharing = {
    rules = []
  }
}
```

Sub-org:

```terraform
import {
  to = anypoint_managed_omni_gateway_cluster.imported
  id = "<organization_id>/<environment_id>/<cluster_id>"
}
```

```shell
terraform import anypoint_managed_omni_gateway_cluster.imported <environment_id>/<cluster_id>
terraform import anypoint_managed_omni_gateway_cluster.imported <organization_id>/<environment_id>/<cluster_id>
```
