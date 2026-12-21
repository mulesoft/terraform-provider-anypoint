terraform {
  required_providers {
    anypoint = {
      source  = "mulesoft/anypoint"
      version = "~> 1.0.0"
    }
  }
}

provider "anypoint" {
  client_id     = var.anypoint_client_id
  client_secret = var.anypoint_client_secret
  base_url      = var.anypoint_base_url
}

# A Dynamic Omni Gateway cluster. The platform adds shards only when an API is
# deployed onto the cluster. This resource does not deploy that API.
resource "anypoint_managed_omni_gateway_cluster" "orders" {
  name            = "orders-cluster"
  environment_id  = var.environment_id
  organization_id = var.organization_id
  target_id       = var.target_id
  release_channel = "edge"
  runtime_version = "1.15.1"

  ingress = {
    last_mile_security  = false
    forward_ssl_session = false
  }

  egress = {
    enabled = false
  }

  # Empty object is valid. The platform fills defaults.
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
      upstreamResponseSeconds = 15
    }
    tracing = {
      enabled = false
    }
  })

  sharing = {
    rules = [
      {
        organizations = { kind = "allChildren" }
        environments  = { kind = "sandbox" }
      }
    ]
  }
}

output "cluster_id" {
  description = "Cluster UUID. Pass this as deployment.omniClusterId when deploying an API."
  value       = anypoint_managed_omni_gateway_cluster.orders.id
}

output "cluster_status" {
  description = "Cluster status. RUNNING does not mean a shard exists."
  value       = anypoint_managed_omni_gateway_cluster.orders.status
}

variable "anypoint_client_id" {
  description = "Anypoint Platform Connected App client ID"
  type        = string
  default     = "<anypoint_connected_app_client_id>"
}

variable "anypoint_client_secret" {
  description = "Anypoint Platform Connected App client secret"
  type        = string
  sensitive   = true
  default     = "<anypoint_connected_app_client_secret>"
}

variable "anypoint_base_url" {
  description = "Anypoint Platform base URL"
  type        = string
  default     = "https://anypoint.mulesoft.com"
}

variable "organization_id" {
  description = "Organization that owns the cluster. Omit the argument to use the connected-app organization."
  type        = string
  default     = null
}

variable "environment_id" {
  description = "Environment that owns the cluster"
  type        = string
  default     = "<environment_id>"
}

variable "target_id" {
  description = "Private space UUID, Runtime Fabric id, or shared-space slug such as cloudhub-eu-west-1"
  type        = string
  default     = "<target_id>"
}
