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

data "anypoint_managed_omni_gateway_clusters" "all" {
  organization_id = var.organization_id
  environment_id  = var.environment_id
}

data "anypoint_managed_omni_gateway_cluster" "one" {
  id              = var.cluster_id
  organization_id = var.organization_id
  environment_id  = var.environment_id
}

output "cluster_names" {
  value = [for cluster in data.anypoint_managed_omni_gateway_clusters.all.clusters : cluster.name]
}

output "cluster_status" {
  value = data.anypoint_managed_omni_gateway_cluster.one.status
}

variable "anypoint_client_id" {
  type    = string
  default = "<anypoint_connected_app_client_id>"
}

variable "anypoint_client_secret" {
  type      = string
  sensitive = true
  default   = "<anypoint_connected_app_client_secret>"
}

variable "anypoint_base_url" {
  type    = string
  default = "https://anypoint.mulesoft.com"
}

variable "organization_id" {
  type    = string
  default = null
}

variable "environment_id" {
  type    = string
  default = "<environment_id>"
}

variable "cluster_id" {
  type    = string
  default = "<cluster_id>"
}
